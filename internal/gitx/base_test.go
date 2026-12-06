package gitx

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func open(t *testing.T, r *testrepo.Repo) Repo {
	t.Helper()
	g, err := Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatalf("Open(%s): %v", r.Dir, err)
	}
	return g
}

func resolve(t *testing.T, r *testrepo.Repo, flag string) evidence.Base {
	t.Helper()
	b, err := ResolveBase(context.Background(), open(t, r), flag)
	if err != nil {
		t.Fatalf("ResolveBase(%q): %v", flag, err)
	}
	return b
}

func TestResolveBaseNoCommits(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "x")
	b := resolve(t, r, "")
	if b.Kind != evidence.BaseEmpty || b.SHA != EmptyTree {
		t.Fatalf("got %+v, want kind empty and the empty tree", b)
	}
}

func TestResolveBaseLocalMain(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "x")
	sha := r.Commit(t, "one")
	b := resolve(t, r, "")
	if b.Kind != evidence.BaseLocalDefault || b.SHA != sha {
		t.Fatalf("got %+v, want local-default at %s", b, sha)
	}
}

func TestResolveBaseFeatureBranch(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "x")
	fork := r.Commit(t, "one")
	r.Git(t, "switch", "-q", "-c", "feature")
	r.Write(t, "b.txt", "y")
	r.Commit(t, "two")
	r.Write(t, "c.txt", "z")
	r.Commit(t, "three")
	b := resolve(t, r, "")
	if b.Kind != evidence.BaseLocalDefault || b.SHA != fork {
		t.Fatalf("got %+v, want local-default at the fork point %s", b, fork)
	}
}

func TestResolveBaseRemoteDefault(t *testing.T) {
	src := testrepo.New(t)
	src.Write(t, "a.txt", "x")
	fork := src.Commit(t, "one")
	r := testrepo.Clone(t, src)
	r.Git(t, "switch", "-q", "-c", "feature")
	r.Write(t, "b.txt", "y")
	r.Commit(t, "two")
	r.Git(t, "branch", "-q", "-D", "main") // only the remote default remains
	b := resolve(t, r, "")
	if b.Kind != evidence.BaseRemoteDefault || b.SHA != fork {
		t.Fatalf("got %+v, want remote-default at %s", b, fork)
	}
}

func TestResolveBaseFlagAndEnv(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "x")
	first := r.Commit(t, "one")
	r.Write(t, "a.txt", "y")
	r.Commit(t, "two")
	if b := resolve(t, r, "HEAD~1"); b.Kind != evidence.BaseFlag || b.SHA != first {
		t.Fatalf("got %+v, want flag at %s", b, first)
	}
	if _, err := ResolveBase(context.Background(), open(t, r), "nope"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("got error %v, want one naming nope", err)
	}
	t.Setenv("TRYSQUARE_BASE", first)
	if b := resolve(t, r, ""); b.Kind != evidence.BaseEnv || b.SHA != first {
		t.Fatalf("got %+v, want env at %s", b, first)
	}
}

func TestReadAt(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "go.mod", "module x\n")
	sha := r.Commit(t, "one")
	r.Write(t, "go.mod", "module y\n")
	g := open(t, r)
	ctx := context.Background()
	if _, ok, err := g.ReadAt(ctx, EmptyTree, "go.mod"); ok || err != nil {
		t.Fatalf("ReadAt(empty tree) = ok %v, err %v; want absent without error", ok, err)
	}
	data, ok, err := g.ReadAt(ctx, sha, "go.mod")
	if err != nil || !ok || string(data) != "module x\n" {
		t.Fatalf("ReadAt(%s, go.mod) = %q, %v, %v; want the committed content", sha, data, ok, err)
	}
	if _, ok, err := g.ReadAt(ctx, sha, "missing.txt"); ok || err != nil {
		t.Fatalf("ReadAt(missing) = ok %v, err %v; want absent without error", ok, err)
	}
}

func TestOpenNotRepo(t *testing.T) {
	_, err := Open(context.Background(), t.TempDir())
	if !errors.Is(err, ErrNotRepo) {
		t.Fatalf("got %v, want ErrNotRepo", err)
	}
}

func TestOpenFromSubdirAndSeries(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "sub/a.txt", "x")
	g, err := Open(context.Background(), filepath.Join(r.Dir, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	if g.Root != r.Dir {
		t.Fatalf("got root %q, want %q", g.Root, r.Dir)
	}
	if s := g.Series(context.Background()); s != "main" {
		t.Fatalf("got series %q on an unborn main branch, want main", s)
	}
	if _, ok, _ := g.HeadCommit(context.Background()); ok {
		t.Fatal("HeadCommit reported a commit in a repo with none")
	}
}

// A base that looks like an option is refused before it reaches git.
func TestResolveBaseRefusesOptionLikeValues(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "a\n")
	r.Commit(t, "base")
	for _, b := range []string{"--output=/tmp/x", "-q"} {
		_, err := ResolveBase(context.Background(), open(t, r), b)
		if err == nil || !strings.Contains(err.Error(), "must not start with") {
			t.Errorf("ResolveBase(%q) = %v, want a refusal", b, err)
		}
	}
}
