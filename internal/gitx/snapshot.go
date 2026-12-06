package gitx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// HeadFiles lists the files that make up the head: tracked files still
// present in the work tree plus untracked files that are not ignored, as
// sorted "/"-separated paths.
func HeadFiles(ctx context.Context, r Repo) ([]string, error) {
	out, err := r.Git(ctx, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	safeDir := map[string]bool{".": true}
	var files []string
	for _, p := range splitZ(out) {
		if seen[p] {
			continue
		}
		seen[p] = true
		if !parentsAreDirs(r.Root, path.Dir(p), safeDir) {
			continue // reached through a symlink: may point outside the repository
		}
		fi, err := os.Lstat(filepath.Join(r.Root, filepath.FromSlash(p)))
		if err != nil || fi.IsDir() {
			continue // deleted in the work tree, or a submodule
		}
		if fi.Mode()&os.ModeSymlink != 0 && !linkStaysInside(r.Root, p) {
			continue // points outside the repository
		}
		files = append(files, p)
	}
	sort.Strings(files)
	return files, nil
}

// linkStaysInside reports whether the symlink at p (relative to root) has a
// relative target that, read lexically from the link's directory, stays
// inside root. Absolute targets never do.
func linkStaysInside(root, p string) bool {
	target, err := os.Readlink(filepath.Join(root, filepath.FromSlash(p)))
	if err != nil || filepath.IsAbs(target) {
		return false
	}
	joined := path.Join(path.Dir(p), filepath.ToSlash(target))
	return joined != ".." && !strings.HasPrefix(joined, "../")
}

// parentsAreDirs reports whether every component of dir (relative to root)
// is a real directory, not a symlink. Results are cached in safe.
func parentsAreDirs(root, dir string, safe map[string]bool) bool {
	if ok, known := safe[dir]; known {
		return ok
	}
	ok := parentsAreDirs(root, path.Dir(dir), safe)
	if ok {
		fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(dir)))
		ok = err == nil && fi.IsDir()
	}
	safe[dir] = ok
	return ok
}

// fingerprintFile adds one file to a fingerprint: its path, whether it is a
// symlink or executable, and a hash of its content (or link target).
func fingerprintFile(h hash.Hash, root, p string) error {
	full := filepath.Join(root, filepath.FromSlash(p))
	fi, err := os.Lstat(full)
	if err != nil {
		return err
	}
	mode := "-"
	var content []byte
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		mode = "l"
		target, err := os.Readlink(full)
		if err != nil {
			return err
		}
		content = []byte(target)
	default:
		if fi.Mode()&0o111 != 0 {
			mode = "x"
		}
		content, err = os.ReadFile(full)
		if err != nil {
			return err
		}
	}
	sum := sha256.Sum256(content)
	fmt.Fprintf(h, "%s\x00%s\x00%x\n", p, mode, sum)
	return nil
}

// Fingerprint identifies the head: any change to the content, mode or set of
// head files changes it. It looks like "sha256:<hex>".
func Fingerprint(ctx context.Context, r Repo) (string, error) {
	files, err := HeadFiles(ctx, r)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, p := range files {
		if err := fingerprintFile(h, r.Root, p); err != nil {
			return "", err
		}
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// SnapshotHead copies the head files into dst and returns their fingerprint.
// An existing dst is replaced: tests that ran there may have changed it.
func SnapshotHead(ctx context.Context, r Repo, dst string) (string, error) {
	if err := os.RemoveAll(dst); err != nil {
		return "", err
	}
	files, err := HeadFiles(ctx, r)
	if err != nil {
		return "", err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", dst, os.Getpid())
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return "", err
	}
	h := sha256.New()
	var links []string
	for _, p := range files {
		if err := fingerprintFile(h, r.Root, p); err != nil {
			os.RemoveAll(tmp)
			return "", err
		}
		src := filepath.Join(r.Root, filepath.FromSlash(p))
		if fi, err := os.Lstat(src); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			links = append(links, p) // created last, so no copy is written through one
			continue
		}
		if err := copyEntry(src, filepath.Join(tmp, filepath.FromSlash(p))); err != nil {
			os.RemoveAll(tmp)
			return "", err
		}
	}
	for _, p := range links {
		if err := copyEntry(filepath.Join(r.Root, filepath.FromSlash(p)), filepath.Join(tmp, filepath.FromSlash(p))); err != nil {
			os.RemoveAll(tmp)
			return "", err
		}
	}
	if err := dropEscapingLinks(tmp); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	if err := commit(tmp, dst); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// SnapshotBase writes the files of commit sha into dst, using a temporary
// index so the repository's own index is never touched. Unlike git archive,
// it keeps files marked export-ignore. An existing dst is replaced: tests
// that ran there may have changed it.
func SnapshotBase(ctx context.Context, r Repo, sha, dst string) error {
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", dst, os.Getpid())
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	if sha != EmptyTree {
		idx, err := os.CreateTemp("", "trysquare-index-*")
		if err != nil {
			return err
		}
		idx.Close()
		os.Remove(idx.Name()) // git wants to create it itself
		defer os.Remove(idx.Name())
		env := gitEnv("GIT_INDEX_FILE=" + idx.Name())
		if _, err := runGit(ctx, r.Root, env, "read-tree", sha); err != nil {
			os.RemoveAll(tmp)
			return err
		}
		if _, err := runGit(ctx, r.Root, env, "checkout-index", "-a", "-f", "--prefix="+tmp+string(filepath.Separator)); err != nil {
			os.RemoveAll(tmp)
			return err
		}
	}
	if err := dropEscapingLinks(tmp); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	return commit(tmp, dst)
}

// dropEscapingLinks removes every symlink in a snapshot that does not
// resolve to a path inside it: absolute targets, chains of relative links
// that climb out, and dangling links (writing through one would create its
// target, possibly outside). Code under test then cannot reach the live
// repository through the snapshot.
func dropEscapingLinks(dir string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.Type()&os.ModeSymlink == 0 {
			return err
		}
		res, err := filepath.EvalSymlinks(p)
		if err == nil {
			if rel, rerr := filepath.Rel(root, res); rerr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil
			}
		}
		return os.Remove(p)
	})
}

// commit moves a finished snapshot into place. If another process got there
// first, its snapshot is kept.
func commit(tmp, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.RemoveAll(tmp)
		if _, statErr := os.Stat(dst); statErr == nil {
			return nil
		}
		return err
	}
	return nil
}

func copyEntry(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
