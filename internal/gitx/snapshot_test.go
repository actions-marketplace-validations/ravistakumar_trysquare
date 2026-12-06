package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func snapshotRepo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.Write(t, ".gitignore", "build/\n")
	r.Write(t, ".gitattributes", "secret.txt export-ignore\n")
	r.Write(t, "tracked.txt", "v1\n")
	r.Write(t, "secret.txt", "kept\n")
	r.Write(t, "gone.txt", "bye\n")
	r.Commit(t, "base")
	r.Write(t, "tracked.txt", "v2\n")
	r.Write(t, "new/untracked.txt", "fresh\n")
	r.Write(t, "build/out.bin", "ignored\n")
	r.Remove(t, "gone.txt")
	return r
}

func TestSnapshotHead(t *testing.T) {
	r := snapshotRepo(t)
	g := open(t, r)
	ctx := context.Background()
	dst := filepath.Join(t.TempDir(), "head")
	fp, err := SnapshotHead(ctx, g, dst)
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dst, "tracked.txt")); got != "v2\n" {
		t.Fatalf("tracked.txt in head snapshot is %q, want the modified content", got)
	}
	if !exists(filepath.Join(dst, "new/untracked.txt")) {
		t.Fatal("untracked file missing from head snapshot")
	}
	if exists(filepath.Join(dst, "build/out.bin")) {
		t.Fatal("ignored file copied into head snapshot")
	}
	if exists(filepath.Join(dst, "gone.txt")) {
		t.Fatal("file deleted in the work tree is in the head snapshot")
	}
	again, err := Fingerprint(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	if again != fp {
		t.Fatalf("Fingerprint %s differs from the snapshot's %s", again, fp)
	}
	r.Write(t, "tracked.txt", "v3\n")
	changed, _ := Fingerprint(ctx, g)
	if changed == fp {
		t.Fatal("fingerprint did not change after editing a file")
	}
}

func TestSnapshotBase(t *testing.T) {
	r := snapshotRepo(t)
	g := open(t, r)
	ctx := context.Background()
	before := r.Git(t, "status", "--porcelain")
	b, err := ResolveBase(ctx, g, "")
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "base")
	if err := SnapshotBase(ctx, g, b.SHA, dst); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dst, "tracked.txt")); got != "v1\n" {
		t.Fatalf("tracked.txt in base snapshot is %q, want the committed content", got)
	}
	if !exists(filepath.Join(dst, "secret.txt")) {
		t.Fatal("export-ignore file missing from the base snapshot")
	}
	if !exists(filepath.Join(dst, "gone.txt")) || exists(filepath.Join(dst, "new")) {
		t.Fatal("base snapshot does not match the base commit")
	}
	if after := r.Git(t, "status", "--porcelain"); after != before {
		t.Fatalf("git status changed from %q to %q", before, after)
	}
	// Tests ran in the snapshot and wrote to it: a second call rebuilds it.
	if err := os.WriteFile(filepath.Join(dst, "marker"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "tracked.txt"), []byte("written by a test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SnapshotBase(ctx, g, b.SHA, dst); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(dst, "marker")) || readFile(t, filepath.Join(dst, "tracked.txt")) != "v1\n" {
		t.Fatal("a snapshot that tests wrote to was reused as it was")
	}
}

func TestSnapshotHeadRebuildsADirtiedSnapshot(t *testing.T) {
	r := snapshotRepo(t)
	g := open(t, r)
	ctx := context.Background()
	dst := filepath.Join(t.TempDir(), "head")
	fp, err := SnapshotHead(ctx, g, dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "tracked.txt"), []byte("written by a test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "left-behind.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := SnapshotHead(ctx, g, dst)
	if err != nil {
		t.Fatal(err)
	}
	if again != fp {
		t.Fatalf("fingerprint %s, want %s", again, fp)
	}
	if got := readFile(t, filepath.Join(dst, "tracked.txt")); got != "v2\n" {
		t.Fatalf("tracked.txt is %q after the second snapshot, want the head content", got)
	}
	if exists(filepath.Join(dst, "left-behind.txt")) {
		t.Fatal("a file written into the old snapshot survived")
	}
}

func TestSnapshotBaseEmptyTree(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "x")
	dst := filepath.Join(t.TempDir(), "base")
	if err := SnapshotBase(context.Background(), open(t, r), EmptyTree, dst); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dst)
	if err != nil || len(entries) != 0 {
		t.Fatalf("empty-tree snapshot has %d entries (err %v), want an empty directory", len(entries), err)
	}
}

func TestSnapshotHeadDoesNotFollowParentSymlinks(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.txt"), []byte("secret outside the repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := testrepo.New(t)
	r.Write(t, "dir/a.txt", "inside\n")
	r.Write(t, "keep.txt", "k\n")
	r.Commit(t, "base")
	// Replace the tracked directory with a symlink that points outside.
	if err := os.RemoveAll(filepath.Join(r.Dir, "dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(r.Dir, "dir")); err != nil {
		t.Fatal(err)
	}
	g := open(t, r)
	files, err := HeadFiles(context.Background(), g)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f == "dir/a.txt" {
			t.Fatalf("HeadFiles lists %s, which is reached through a symlinked directory", f)
		}
	}
	dst := filepath.Join(t.TempDir(), "head")
	if _, err := SnapshotHead(context.Background(), g, dst); err != nil {
		t.Fatal(err)
	}
	// A symlink pointing outside the repository is left out entirely, so
	// tests run in the snapshot cannot reach through it.
	if fi, err := os.Lstat(filepath.Join(dst, "dir")); err == nil {
		t.Fatalf("snapshot holds %v at dir, which points outside the repository", fi.Mode())
	}
	if _, err := os.Stat(filepath.Join(dst, "keep.txt")); err != nil {
		t.Fatalf("snapshot lost an ordinary file: %v", err)
	}
}

func TestSnapshotHeadKeepsInternalSymlinks(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "real/a.txt", "a\n")
	if err := os.Symlink("real/a.txt", filepath.Join(r.Dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	r.Commit(t, "base")
	dst := filepath.Join(t.TempDir(), "head")
	if _, err := SnapshotHead(context.Background(), open(t, r), dst); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(dst, "link.txt")); err != nil || target != "real/a.txt" {
		t.Fatalf("internal symlink not kept: %q, %v", target, err)
	}
}

// A chain of relative links can leave the tree although each link, read
// alone, stays inside it.
func chainRepo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.Write(t, "d/e/keep.txt", "k\n")
	if err := os.Symlink("../..", filepath.Join(r.Dir, "d/e/up")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("d/e/up/../../../ESCAPED", filepath.Join(r.Dir, "leak")); err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(r.Dir, "d/e/keep.txt")
	if err := os.Symlink(abs, filepath.Join(r.Dir, "abs")); err != nil {
		t.Fatal(err)
	}
	r.Commit(t, "base")
	return r
}

func TestSnapshotsDropEscapingLinkChains(t *testing.T) {
	r := chainRepo(t)
	g := open(t, r)
	head := filepath.Join(t.TempDir(), "head")
	if _, err := SnapshotHead(context.Background(), g, head); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "base")
	sha := strings.TrimSpace(r.Git(t, "rev-parse", "HEAD"))
	if err := SnapshotBase(context.Background(), g, sha, base); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{head, base} {
		for _, name := range []string{"leak", "abs"} {
			if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
				t.Errorf("%s: %s kept; it resolves outside the snapshot", dir, name)
			}
		}
		if _, err := os.Lstat(filepath.Join(dir, "d/e/keep.txt")); err != nil {
			t.Errorf("%s: regular file lost: %v", dir, err)
		}
	}
}
