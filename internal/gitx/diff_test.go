package gitx

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func lines(n int, f func(i int) string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString(f(i))
		b.WriteByte('\n')
	}
	return b.String()
}

func plain(i int) string { return "line " + string(rune('a'+i%26)) + " " + strings.Repeat("x", i) }

func diff(t *testing.T, r *testrepo.Repo) evidence.ChangeSet {
	t.Helper()
	g := open(t, r)
	b, err := ResolveBase(context.Background(), g, "")
	if err != nil {
		t.Fatal(err)
	}
	cs, err := Diff(context.Background(), g, b)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	return cs
}

func file(t *testing.T, cs evidence.ChangeSet, path string) evidence.FileChange {
	t.Helper()
	for _, f := range cs.Files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("change set has no file %q: %+v", path, cs.Files)
	return evidence.FileChange{}
}

// twoHunkRepo commits a 30-line file, then edits lines 3 and 20-21 in the
// work tree.
func twoHunkRepo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.Write(t, "f.txt", lines(30, plain))
	r.Commit(t, "base")
	r.Write(t, "f.txt", lines(30, func(i int) string {
		if i == 3 || i == 20 || i == 21 {
			return "changed " + plain(i)
		}
		return plain(i)
	}))
	return r
}

func TestDiffModifiedTwoHunks(t *testing.T) {
	f := file(t, diff(t, twoHunkRepo(t)), "f.txt")
	want := []evidence.LineRange{rg(3, 3), rg(20, 21)}
	if f.Status != evidence.StatusModified || !reflect.DeepEqual(f.Added, want) {
		t.Fatalf("got status %q ranges %v, want modified %v", f.Status, f.Added, want)
	}
	if f.AddedLines != 3 || f.DeletedLines != 3 {
		t.Fatalf("got +%d -%d, want +3 -3", f.AddedLines, f.DeletedLines)
	}
}

func TestDiffPureDeletion(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "f.txt", lines(10, plain))
	r.Commit(t, "base")
	r.Write(t, "f.txt", lines(10, func(i int) string {
		if i == 5 || i == 6 {
			return ""
		}
		return plain(i)
	}))
	// Remove lines 5 and 6 entirely.
	var keep []string
	for i := 1; i <= 10; i++ {
		if i != 5 && i != 6 {
			keep = append(keep, plain(i))
		}
	}
	r.Write(t, "f.txt", strings.Join(keep, "\n")+"\n")
	f := file(t, diff(t, r), "f.txt")
	if len(f.Added) != 0 || f.DeletedLines != 2 {
		t.Fatalf("got ranges %v and -%d, want no ranges and -2", f.Added, f.DeletedLines)
	}
}

func TestDiffDeletedFile(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "gone.txt", "a\nb\n")
	r.Commit(t, "base")
	r.Remove(t, "gone.txt")
	f := file(t, diff(t, r), "gone.txt")
	if f.Status != evidence.StatusDeleted || len(f.Added) != 0 || f.DeletedLines != 2 {
		t.Fatalf("got %+v, want deleted with no ranges and 2 deleted lines", f)
	}
}

func TestDiffRenameWithEdit(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "old.txt", lines(20, plain))
	r.Commit(t, "base")
	r.Git(t, "mv", "old.txt", "new.txt")
	r.Write(t, "new.txt", lines(20, func(i int) string {
		if i == 7 {
			return "edited"
		}
		return plain(i)
	}))
	r.Git(t, "add", "new.txt")
	cs := diff(t, r)
	f := file(t, cs, "new.txt")
	if f.Status != evidence.StatusRenamed || f.OldPath != "old.txt" || !reflect.DeepEqual(f.Added, []evidence.LineRange{rg(7, 7)}) {
		t.Fatalf("got %+v, want renamed from old.txt with line 7 changed", f)
	}
	if len(cs.Files) != 1 {
		t.Fatalf("got %d files, want 1", len(cs.Files))
	}
}

func TestDiffUntrackedOddName(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "x\n")
	r.Commit(t, "base")
	r.Write(t, "new dir/ünï code.go", "package x\n\nfunc F() {}\n")
	f := file(t, diff(t, r), "new dir/ünï code.go")
	if f.Status != evidence.StatusAdded || !reflect.DeepEqual(f.Added, []evidence.LineRange{rg(1, 3)}) || f.AddedLines != 3 {
		t.Fatalf("got %+v, want added lines 1-3", f)
	}
}

func TestDiffBinaryUntracked(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "x\n")
	r.Commit(t, "base")
	r.Write(t, "blob.bin", "ab\x00cd\n")
	f := file(t, diff(t, r), "blob.bin")
	if !f.Binary || len(f.Added) != 0 {
		t.Fatalf("got %+v, want binary with no ranges", f)
	}
}

func TestDiffHostileConfig(t *testing.T) {
	r := twoHunkRepo(t)
	for _, kv := range [][2]string{
		{"diff.noprefix", "true"}, {"color.ui", "always"}, {"color.diff", "always"},
		{"core.quotepath", "true"}, {"diff.external", "false"}, {"diff.mnemonicPrefix", "true"},
		{"diff.renames", "false"}, {"diff.relative", "true"},
	} {
		r.Git(t, "config", kv[0], kv[1])
	}
	r.Write(t, "sp ace.txt", "new\n")
	cs := diff(t, r)
	f := file(t, cs, "f.txt")
	if want := []evidence.LineRange{rg(3, 3), rg(20, 21)}; !reflect.DeepEqual(f.Added, want) {
		t.Fatalf("with hostile config got ranges %v, want %v", f.Added, want)
	}
	file(t, cs, "sp ace.txt")
}

func TestDiffNoCommits(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.go", "package a\n")
	r.Write(t, "b/b.go", "package b\n")
	r.Write(t, "go.mod", "module x\n")
	cs := diff(t, r)
	if len(cs.Files) != 3 {
		t.Fatalf("got %d files, want 3: %+v", len(cs.Files), cs.Files)
	}
	for _, f := range cs.Files {
		if f.Status != evidence.StatusAdded {
			t.Fatalf("file %s has status %q, want added", f.Path, f.Status)
		}
	}
	if cs.Files[0].Path != "a.go" || cs.Files[1].Path != "b/b.go" {
		t.Fatalf("files are not sorted by path: %+v", cs.Files)
	}
}

func TestDiffStagedInUnbornRepo(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.go", "package a\n")
	r.Git(t, "add", "a.go")
	r.Write(t, "b.go", "package b\n")
	cs := diff(t, r)
	if len(cs.Files) != 2 {
		t.Fatalf("got %+v, want a.go and b.go once each", cs.Files)
	}
}

func rg(start, end int) evidence.LineRange { return evidence.LineRange{Start: start, End: end} }

func TestDiffInterHunkContextConfig(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", lines(12, plain))
	r.Commit(t, "base")
	r.Git(t, "config", "diff.interHunkContext", "10")
	r.Write(t, "a.txt", strings.Replace(strings.Replace(lines(12, plain), plain(3), "changed 3", 1), plain(8), "changed 8", 1))
	f := file(t, diff(t, r), "a.txt")
	if want := []evidence.LineRange{{Start: 3, End: 3}, {Start: 8, End: 8}}; !reflect.DeepEqual(f.Added, want) {
		t.Fatalf("with diff.interHunkContext=10 got %v, want %v", f.Added, want)
	}
}

func TestDiffFileBecomesSymlink(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "a\n")
	r.Write(t, "b.txt", "b\n")
	r.Commit(t, "base")
	r.Remove(t, "b.txt")
	if err := os.Symlink("a.txt", filepath.Join(r.Dir, "b.txt")); err != nil {
		t.Fatal(err)
	}
	cs := diff(t, r)
	if f := file(t, cs, "b.txt"); f.Status != evidence.StatusModified {
		t.Fatalf("b.txt %+v", f)
	}
}

func TestDiffUntrackedSymlinkToDirAndNestedRepo(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "a\n")
	r.Commit(t, "base")
	if err := os.Symlink(t.TempDir(), filepath.Join(r.Dir, "outside")); err != nil {
		t.Fatal(err)
	}
	nested := testrepo.New(t)
	nested.Write(t, "x.txt", "x\n")
	nested.Commit(t, "n")
	if err := os.Rename(nested.Dir, filepath.Join(r.Dir, "nested")); err != nil {
		t.Fatal(err)
	}
	cs := diff(t, r)
	for _, f := range cs.Files {
		if strings.HasPrefix(f.Path, "nested") {
			t.Errorf("nested repository listed as a change: %+v", f)
		}
	}
}

func TestDiffSubmoduleLogConfig(t *testing.T) {
	sub := testrepo.New(t)
	sub.Write(t, "s.txt", "1\n")
	sub.Commit(t, "s1")
	r := testrepo.New(t)
	r.Write(t, "a.txt", "a\n")
	r.Git(t, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub.Dir, "sub")
	r.Commit(t, "base")
	r.Git(t, "config", "diff.submodule", "log")
	sub.Write(t, "s.txt", "2\n")
	sub.Commit(t, "s2")
	r.Git(t, "-C", "sub", "-c", "protocol.file.allow=always", "pull", "-q", "origin", "HEAD")
	cs := diff(t, r)
	if f := file(t, cs, "sub"); f.Status != evidence.StatusModified {
		t.Fatalf("sub %+v", f)
	}
}
