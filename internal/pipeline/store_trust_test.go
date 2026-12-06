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
