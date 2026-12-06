// Package testrepo builds throwaway git repositories for tests.
//
// Every repository lives in t.TempDir() and every git call runs with a
// hermetic environment: no global or system config, and fixed author and
// committer identities and dates, so commit SHAs are the same on every run.
package testrepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Repo is a fixture git repository.
type Repo struct{ Dir string }

// GitEnv is the environment fixture git commands run with.
func GitEnv() []string {
	return append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Fixture",
		"GIT_AUTHOR_EMAIL=fixture@example.com",
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z",
		"GIT_COMMITTER_NAME=Fixture",
		"GIT_COMMITTER_EMAIL=fixture@example.com",
		"GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
	)
}

// New creates an empty repository on branch main.
func New(t testing.TB) *Repo {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repo{Dir: dir}
	r.Git(t, "init", "-q", "-b", "main", "--template=")
	return r
}

// Git runs git in the repository and returns its stdout. It fails the test
// on a non-zero exit.
func (r *Repo) Git(t testing.TB, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Dir
	cmd.Env = GitEnv()
	out, err := cmd.Output()
	if err != nil {
		msg := err.Error()
		if ee, ok := err.(*exec.ExitError); ok {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		t.Fatalf("git %s: %s", strings.Join(args, " "), msg)
	}
	return string(out)
}

// Write creates or replaces a file, making parent directories.
func (r *Repo) Write(t testing.TB, path, content string) {
	t.Helper()
	full := filepath.Join(r.Dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Remove deletes a file from the work tree.
func (r *Repo) Remove(t testing.TB, path string) {
	t.Helper()
	if err := os.Remove(filepath.Join(r.Dir, filepath.FromSlash(path))); err != nil {
		t.Fatal(err)
	}
}

// Commit stages everything and commits it, returning the new commit's SHA.
func (r *Repo) Commit(t testing.TB, msg string) string {
	t.Helper()
	r.Git(t, "add", "-A")
	r.Git(t, "commit", "-q", "--allow-empty", "-m", msg)
	return strings.TrimSpace(r.Git(t, "rev-parse", "HEAD"))
}

// GoModule writes a go.mod for module with no dependencies.
func (r *Repo) GoModule(t testing.TB, module string) {
	t.Helper()
	r.Write(t, "go.mod", "module "+module+"\n\ngo 1.24\n")
}

// Clone clones src into a new temp directory, so the clone has an origin
// remote with refs/remotes/origin/HEAD set.
func Clone(t testing.TB, src *Repo) *Repo {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repo{Dir: dir}
	r.Git(t, "clone", "-q", "--template=", src.Dir, dir)
	return r
}
