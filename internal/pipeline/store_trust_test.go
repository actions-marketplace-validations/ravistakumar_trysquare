package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A repository that commits files under .trysquare could plant base test
// results or runs that trysquare would then trust (or symlinks that send
// its writes elsewhere). trysquare refuses such a store.
func TestRefusesStoreTrackedByTheRepository(t *testing.T) {
	r := calcRepo(t)
	r.Write(t, ".trysquare/cache/base-tests-0.json", "{}\n")
	r.Git(t, "add", "-f", ".trysquare/cache/base-tests-0.json")
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a - b }\n")
	_, err := Run(context.Background(), Options{RepoDir: r.Dir, NoMutation: true})
	if err == nil || !strings.Contains(err.Error(), "tracks files under") {
		t.Fatalf("Run = %v, want an error about tracked store files", err)
	}
	if _, err := StoreDir(context.Background(), Options{RepoDir: r.Dir}); err == nil {
		t.Fatal("StoreDir accepted a tracked store")
	}
}

func TestRefusesSymlinkedStore(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(r.Dir, ".trysquare")); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a - b }\n")
	_, err := Run(context.Background(), Options{RepoDir: r.Dir, NoMutation: true})
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("Run = %v, want an error about the symlink", err)
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("wrote %d entries through the symlink", len(ents))
	}
}

// With --in-place (as in CI) the tests run in the checkout and can write to
// the store, so a stored run is never reused: a pull request's tests could
// otherwise plant the result of a later push.
func TestInPlaceNeverReusesARun(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a - b }\n")
	o := Options{RepoDir: r.Dir, StoreDir: filepath.Join(t.TempDir(), "s"), NoMutation: true, InPlace: true}
	first, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	reused := false
	o.Progress = func(p Progress) {
		if p.Stage == "reuse" {
			reused = true
		}
	}
	second, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if reused || second.RunID == first.RunID {
		t.Fatalf("in-place run reused %s", first.RunID)
	}
}

// On a case-insensitive file system (macOS by default) .TrySquare is the
// same directory as .trysquare, so tracked files under it count too.
func TestRefusesStoreTrackedUnderAnotherCase(t *testing.T) {
	r := calcRepo(t)
	r.Write(t, ".TrySquare/cache/base-tests-0.json", "{}\n")
	if _, err := os.Stat(filepath.Join(r.Dir, ".trysquare", "cache")); err != nil {
		t.Skip("case-sensitive file system")
	}
	r.Git(t, "add", "-f", ".TrySquare/cache/base-tests-0.json")
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a - b }\n")
	if _, err := StoreDir(context.Background(), Options{RepoDir: r.Dir}); err == nil || !strings.Contains(err.Error(), "tracks files under") {
		t.Fatalf("StoreDir = %v, want a refusal", err)
	}
}

// With --in-place the head's tests share the checkout with the store, so
// cached base results are not read either: the base tests always run.
func TestInPlaceNeverReadsTheBaseCache(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a - b }\n")
	o := Options{RepoDir: r.Dir, StoreDir: filepath.Join(t.TempDir(), "s"), NoMutation: true, InPlace: true}
	if _, err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	cached := false
	o.Progress = func(p Progress) {
		if p.Stage == "tests-base" && strings.Contains(p.Message, "from cache") {
			cached = true
		}
	}
	if _, err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if cached {
		t.Fatal("an in-place run read base results from the cache")
	}
}
