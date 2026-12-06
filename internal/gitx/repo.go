// Package gitx reads what trysquare needs from git: the base commit, the
// change set, file contents at a commit, and snapshots of base and head.
//
// It never writes to the repository. Every git call forces the options that
// would otherwise let a user's configuration change the output (prefixes,
// colour, quoting, external diff drivers) and disables optional locks, so a
// run cannot interfere with an editor or agent using the same repository.
package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ravistakumar/trysquare/internal/procx"
)

// EmptyTree is git's well-known ID for a tree with no files. A repository
// with no commits is compared against it.
const EmptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// ErrNotRepo reports a directory outside any git work tree.
var ErrNotRepo = errors.New("not inside a git work tree")

// Repo is a git work tree.
type Repo struct {
	Root string // absolute, symlinks resolved
}

var forced = []string{
	"-c", "core.quotepath=off",
	"-c", "color.ui=never",
	"-c", "diff.noprefix=false",
	"-c", "diff.mnemonicPrefix=false",
	"-c", "diff.relative=false",
	"-c", "diff.external=",
	"-c", "core.fsmonitor=false",
}

func gitEnv(extra ...string) []string {
	env := append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C", "GIT_PAGER=cat")
	return append(env, extra...)
}

func runGit(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	stdout, stderr, res, err := procx.Output(ctx, procx.Cmd{
		Name: "git",
		Args: append(append([]string(nil), forced...), args...),
		Dir:  dir,
		Env:  env,
	})
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return stdout, &GitError{Args: args, Stderr: strings.TrimSpace(string(stderr)), ExitCode: res.ExitCode}
	}
	return stdout, nil
}

// GitError is a git command that exited non-zero.
type GitError struct {
	Args     []string
	Stderr   string
	ExitCode int
}

func (e *GitError) Error() string {
	return fmt.Sprintf("git %s: exit %d: %s", strings.Join(e.Args, " "), e.ExitCode, e.Stderr)
}

// Open finds the work tree containing dir.
func Open(ctx context.Context, dir string) (Repo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Repo{}, err
	}
	out, err := runGit(ctx, abs, gitEnv(), "rev-parse", "--show-toplevel")
	if err != nil {
		var ge *GitError
		if errors.As(err, &ge) {
			return Repo{}, fmt.Errorf("%s: %w", abs, ErrNotRepo)
		}
		return Repo{}, err
	}
	root, err := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	if err != nil {
		return Repo{}, err
	}
	return Repo{Root: root}, nil
}

// Git runs git at the root of the work tree and returns its stdout.
func (r Repo) Git(ctx context.Context, args ...string) ([]byte, error) {
	return runGit(ctx, r.Root, gitEnv(), args...)
}

// ReadAt returns the content of path at commit or tree sha. ok is false when
// the path does not exist there.
func (r Repo) ReadAt(ctx context.Context, sha, path string) (data []byte, ok bool, err error) {
	if sha == EmptyTree || sha == "" {
		return nil, false, nil
	}
	out, err := r.Git(ctx, "ls-tree", "-z", sha, "--", path)
	if err != nil {
		return nil, false, err
	}
	if len(out) == 0 {
		return nil, false, nil
	}
	data, err = r.Git(ctx, "cat-file", "blob", sha+":"+path)
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// HeadCommit returns the SHA of HEAD; ok is false when HEAD is unborn.
func (r Repo) HeadCommit(ctx context.Context) (sha string, ok bool, err error) {
	out, err := r.Git(ctx, "rev-parse", "--verify", "-q", "HEAD^{commit}")
	if err != nil {
		var ge *GitError
		if errors.As(err, &ge) {
			return "", false, nil
		}
		return "", false, err
	}
	return strings.TrimSpace(string(out)), true, nil
}

// Series names the line of work a run belongs to: $TRYSQUARE_SERIES, else
// the current branch (also when it has no commits yet), else "detached".
func (r Repo) Series(ctx context.Context) string {
	if s := os.Getenv("TRYSQUARE_SERIES"); s != "" {
		return s
	}
	out, err := r.Git(ctx, "symbolic-ref", "--short", "-q", "HEAD")
	if err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	return "detached"
}

// GitVersion returns the output of git --version, or "" on failure.
func (r Repo) GitVersion(ctx context.Context) string {
	out, err := r.Git(ctx, "--version")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// resolveCommit returns the commit a revision names, or ok false.
func (r Repo) resolveCommit(ctx context.Context, rev string) (string, bool, error) {
	out, err := r.Git(ctx, "rev-parse", "--verify", "-q", rev+"^{commit}")
	if err != nil {
		var ge *GitError
		if errors.As(err, &ge) {
			return "", false, nil
		}
		return "", false, err
	}
	return strings.TrimSpace(string(out)), true, nil
}
