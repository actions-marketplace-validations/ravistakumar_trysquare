package testrepo

import (
	"strings"
	"testing"
)

func TestRepoCommit(t *testing.T) {
	shas := make([]string, 2)
	for i := range shas {
		r := New(t)
		r.GoModule(t, "example.com/x")
		r.Write(t, "a.go", "package x\n")
		shas[i] = r.Commit(t, "first")
		log := strings.TrimSpace(r.Git(t, "log", "--oneline"))
		if n := len(strings.Split(log, "\n")); n != 1 {
			t.Fatalf("got %d commits, want 1: %q", n, log)
		}
	}
	if shas[0] != shas[1] {
		t.Fatalf("commit SHAs differ across runs (%s vs %s); fixture commits must be deterministic", shas[0], shas[1])
	}
}

func TestRepoRemove(t *testing.T) {
	r := New(t)
	r.Write(t, "dir/a.txt", "x")
	r.Commit(t, "one")
	r.Remove(t, "dir/a.txt")
	if got := r.Git(t, "status", "--porcelain"); !strings.Contains(got, "D dir/a.txt") {
		t.Fatalf("status %q does not show the deletion", got)
	}
}
