package gitx

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

var diffOpts = []string{"--no-ext-diff", "--no-color", "--no-textconv", "--find-renames", "--src-prefix=a/", "--dst-prefix=b/", "--inter-hunk-context=0", "--submodule=short"}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// Diff returns the change from the base tree to the work tree: tracked files
// as git diff sees them, plus untracked, non-ignored files as added.
//
// File names come from `git diff --name-status -z`, never from patch headers,
// which quote and escape unusual names. The Nth section of the patch belongs
// to the Nth name-status entry, since both are produced with the same options.
func Diff(ctx context.Context, r Repo, base evidence.Base) (evidence.ChangeSet, error) {
	names, err := r.Git(ctx, append(append([]string{"diff", "--name-status", "-z"}, diffOpts...), base.SHA, "--")...)
	if err != nil {
		return evidence.ChangeSet{}, err
	}
	files, parts, err := parseNameStatus(names)
	if err != nil {
		return evidence.ChangeSet{}, err
	}
	patch, err := r.Git(ctx, append(append([]string{"diff", "--unified=0"}, diffOpts...), base.SHA, "--")...)
	if err != nil {
		return evidence.ChangeSet{}, err
	}
	sections := splitSections(patch)
	want := 0
	for _, n := range parts {
		want += n
	}
	if len(sections) != want {
		return evidence.ChangeSet{}, fmt.Errorf("git diff listed %d files (%d patch sections) but its patch has %d sections", len(files), want, len(sections))
	}
	next := 0
	for i := range files {
		for k := 0; k < parts[i]; k++ {
			applySection(&files[i], sections[next])
			next++
		}
	}

	untracked, err := r.Git(ctx, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return evidence.ChangeSet{}, err
	}
	for _, p := range splitZ(untracked) {
		fc, ok, err := untrackedFile(r.Root, p)
		if err != nil {
			return evidence.ChangeSet{}, err
		}
		if ok {
			files = append(files, fc)
		}
	}

	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	cs := evidence.ChangeSet{Files: files}
	if cs.Files == nil {
		cs.Files = []evidence.FileChange{}
	}
	for _, f := range files {
		cs.AddedLines += f.AddedLines
		cs.DeletedLines += f.DeletedLines
	}
	return cs, nil
}

func splitZ(b []byte) []string {
	var out []string
	for _, f := range bytes.Split(b, []byte{0}) {
		if len(f) > 0 {
			out = append(out, string(f))
		}
	}
	return out
}

// parseNameStatus returns the files and how many patch sections each has:
// a type change (a file replaced by a symlink, say) has two, the old side
// removed and the new side added.
func parseNameStatus(b []byte) ([]evidence.FileChange, []int, error) {
	fields := strings.Split(string(b), "\x00")
	var out []evidence.FileChange
	var parts []int
	for i := 0; i < len(fields); {
		code := fields[i]
		if code == "" {
			i++
			continue
		}
		switch code[0] {
		case 'R', 'C':
			if i+2 >= len(fields) {
				return nil, nil, fmt.Errorf("truncated name-status entry %q", code)
			}
			st := evidence.StatusRenamed
			old := fields[i+1]
			if code[0] == 'C' {
				st, old = evidence.StatusAdded, ""
			}
			out = append(out, evidence.FileChange{Path: fields[i+2], OldPath: old, Status: st})
			parts = append(parts, 1)
			i += 3
		default:
			if i+1 >= len(fields) {
				return nil, nil, fmt.Errorf("truncated name-status entry %q", code)
			}
			st := evidence.StatusModified
			switch code[0] {
			case 'A':
				st = evidence.StatusAdded
			case 'D':
				st = evidence.StatusDeleted
			}
			out = append(out, evidence.FileChange{Path: fields[i+1], Status: st})
			if code[0] == 'T' {
				parts = append(parts, 2)
			} else {
				parts = append(parts, 1)
			}
			i += 2
		}
	}
	return out, parts, nil
}

// splitSections cuts a patch at each "diff --git" or "diff --cc" header.
func splitSections(patch []byte) [][]string {
	var out [][]string
	for _, line := range strings.Split(string(patch), "\n") {
		if strings.HasPrefix(line, "diff --git ") || strings.HasPrefix(line, "diff --cc ") {
			out = append(out, nil)
		}
		if n := len(out); n > 0 {
			out[n-1] = append(out[n-1], line)
		}
	}
	return out
}

func applySection(f *evidence.FileChange, lines []string) {
	inHunk := false
	for _, line := range lines {
		if m := hunkHeader.FindStringSubmatch(line); m != nil {
			inHunk = true
			start, _ := strconv.Atoi(m[3])
			count := 1
			if m[4] != "" {
				count, _ = strconv.Atoi(m[4])
			}
			if count > 0 {
				f.Added = append(f.Added, evidence.LineRange{Start: start, End: start + count - 1})
			}
			continue
		}
		if !inHunk {
			if strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch") {
				f.Binary = true
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "+"):
			f.AddedLines++
		case strings.HasPrefix(line, "-"):
			f.DeletedLines++
		}
	}
}

// untrackedFile describes an untracked file as added. Directories (a
// nested repository or worktree) are skipped, as snapshots skip them; a
// symlink is one line, its target, as git would store it.
func untrackedFile(root, rel string) (evidence.FileChange, bool, error) {
	fc := evidence.FileChange{Path: rel, Status: evidence.StatusAdded}
	path := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(rel, "/")))
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return fc, false, nil // removed between listing and reading
	}
	if err != nil {
		return fc, false, err
	}
	switch {
	case info.IsDir():
		return fc, false, nil
	case info.Mode()&os.ModeSymlink != 0:
		fc.Added, fc.AddedLines = []evidence.LineRange{{Start: 1, End: 1}}, 1
		return fc, true, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fc, false, nil
		}
		return fc, false, err
	}
	head := data
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		fc.Binary = true
		return fc, true, nil
	}
	n := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	if n > 0 {
		fc.Added = []evidence.LineRange{{Start: 1, End: n}}
	}
	fc.AddedLines = n
	return fc, true, nil
}
