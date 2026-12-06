package store

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

var t0 = time.Date(2026, 12, 5, 18, 12, 3, 0, time.UTC)

func TestOpenIgnoresItself(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".trysquare")
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil || string(b) != "*\n" {
		t.Fatalf(".gitignore = %q, %v; want \"*\\n\"", b, err)
	}
}

func TestNewRunID(t *testing.T) {
	if got := NewRunID(t0, "sha256:9b7e4d2aa"); got != "run_20261205T181203Z_9b7e" {
		t.Fatalf("NewRunID = %q", got)
	}
}

func TestPaths(t *testing.T) {
	s := &Store{Dir: "/x/.trysquare"}
	if got := s.SnapshotDir("head", "abc"); got != "/x/.trysquare/snapshots/head-abc" {
		t.Errorf("SnapshotDir = %q", got)
	}
	if got := s.CachePath("base-tests-1.json"); got != "/x/.trysquare/cache/base-tests-1.json" {
		t.Errorf("CachePath = %q", got)
	}
	if got := s.RunDir("run_1"); got != "/x/.trysquare/runs/run_1" {
		t.Errorf("RunDir = %q", got)
	}
}

func TestSaveLoadList(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		e := &evidence.Evidence{Schema: evidence.Schema, RunID: fmt.Sprintf("run_2026120%dT000000Z_aaaa", i+1), StartedAt: t0.Add(time.Duration(i) * time.Hour)}
		report := []byte(fmt.Sprintf("# report %d\n", i))
		if err := s.Save(e, map[string][]byte{"report.md": report}); err != nil {
			t.Fatal(err)
		}
		onDisk, err := os.ReadFile(filepath.Join(s.RunDir(e.RunID), "report.md"))
		if err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("sha256:%x", sha256.Sum256(onDisk)); e.Files["report.md"] != want {
			t.Fatalf("Files[report.md] = %q, want %q", e.Files["report.md"], want)
		}
		if _, err := os.Stat(filepath.Join(s.RunDir(e.RunID), "evidence.json")); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := s.Load("latest")
	if err != nil {
		t.Fatal(err)
	}
	if latest.RunID != "run_20261203T000000Z_aaaa" || latest.Files["report.md"] == "" {
		t.Fatalf("latest = %s %v", latest.RunID, latest.Files)
	}
	all, err := s.List()
	if err != nil || len(all) != 3 || all[0].RunID != latest.RunID || all[2].RunID != "run_20261201T000000Z_aaaa" {
		t.Fatalf("List = %v, %v", all, err)
	}
}

func TestLoadRejectsPaths(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"../x", "run_1/../../etc", "", "/etc/passwd", "evidence"} {
		if _, err := s.Load(id); err == nil {
			t.Errorf("Load(%q) succeeded", id)
		}
	}
	if _, err := s.Load("latest"); err == nil {
		t.Errorf("Load(latest) on an empty store succeeded")
	}
}

func save(t *testing.T, s *Store, id string, at time.Time, key evidence.RunKey, status string) {
	t.Helper()
	e := &evidence.Evidence{RunID: id, StartedAt: at, Series: "main", Key: key, Verdict: evidence.Verdict{Status: status}}
	if err := s.Save(e, nil); err != nil {
		t.Fatal(err)
	}
}

func TestFind(t *testing.T) {
	s, _ := Open(t.TempDir())
	k := evidence.RunKey{Fingerprint: "sha256:aa", BaseSHA: "b", Options: "full"}
	save(t, s, "run_1", t0, k, evidence.StatusComplete)
	save(t, s, "run_2", t0.Add(time.Minute), k, evidence.StatusStale)
	save(t, s, "run_3", t0.Add(2*time.Minute), evidence.RunKey{Fingerprint: "sha256:bb"}, evidence.StatusComplete)
	e, ok := s.Find(k)
	if !ok || e.RunID != "run_1" {
		t.Fatalf("Find = %v, %v; want run_1 (stale runs are not reused)", e, ok)
	}
	k.Options = "nomut"
	if _, ok := s.Find(k); ok {
		t.Error("Find matched different options")
	}
}

func TestPrevious(t *testing.T) {
	s, _ := Open(t.TempDir())
	save(t, s, "run_20261205T100000Z_aa", t0, evidence.RunKey{}, evidence.StatusComplete)
	save(t, s, "run_20261205T110000Z_aa", t0.Add(time.Hour), evidence.RunKey{}, evidence.StatusStale)
	save(t, s, "run_20261205T120000Z_aa", t0.Add(2*time.Hour), evidence.RunKey{}, evidence.StatusIncomplete)
	save(t, s, "run_20261205T130000Z_aa", t0.Add(3*time.Hour), evidence.RunKey{}, evidence.StatusComplete)
	e, ok := s.Previous("main", t0.Add(2*time.Hour+time.Minute))
	if !ok || e.RunID != "run_20261205T120000Z_aa" {
		t.Fatalf("Previous = %v, %v", e, ok)
	}
	if _, ok := s.Previous("other", t0.Add(24*time.Hour)); ok {
		t.Error("Previous crossed series")
	}
}

func TestLockWaits(t *testing.T) {
	s, _ := Open(t.TempDir())
	unlock, err := s.Lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() {
		u, err := s.Lock(context.Background())
		if err == nil {
			u()
		}
		got <- err
	}()
	select {
	case err := <-got:
		t.Fatalf("second Lock returned while the first was held: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second Lock did not get the lock after unlock")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	u, _ := s.Lock(context.Background())
	defer u()
	if _, err := s.Lock(ctx); err == nil {
		t.Error("Lock ignored its context")
	}
}

func TestLockTakesOverDeadHolder(t *testing.T) {
	s, _ := Open(t.TempDir())
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	stale := fmt.Sprintf("pid %d\nstarted %s\n", cmd.Process.Pid, time.Now().UTC().Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(s.Dir, "lock"), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	unlock, err := s.Lock(ctx)
	if err != nil {
		t.Fatalf("lock of a dead pid was not taken over: %v", err)
	}
	unlock()
}

func TestPrune(t *testing.T) {
	s, _ := Open(t.TempDir())
	for i := 0; i < 23; i++ {
		fp := fmt.Sprintf("sha256:%016x", i)
		save(t, s, fmt.Sprintf("run_20261205T%06dZ_aa", i), t0.Add(time.Duration(i)*time.Minute),
			evidence.RunKey{Fingerprint: fp}, evidence.StatusComplete)
		os.MkdirAll(s.SnapshotDir("head", fp[7:23]), 0o755)
	}
	os.MkdirAll(filepath.Join(s.Dir, "work", "run_old"), 0o755)
	old := s.CachePath("base-tests-old.json")
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, []byte("{}"), 0o644)
	os.Chtimes(old, t0.Add(-time.Hour), t0.Add(-time.Hour))
	if err := s.Prune(20); err != nil {
		t.Fatal(err)
	}
	all, _ := s.List()
	if len(all) != 20 || all[19].RunID != "run_20261205T000003Z_aa" {
		t.Fatalf("kept %d runs, oldest %s", len(all), all[len(all)-1].RunID)
	}
	if _, err := os.Stat(s.SnapshotDir("head", fmt.Sprintf("%016x", 2))); !os.IsNotExist(err) {
		t.Error("snapshot of a pruned run kept")
	}
	if _, err := os.Stat(s.SnapshotDir("head", fmt.Sprintf("%016x", 3))); err != nil {
		t.Error("snapshot of a kept run removed")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "work")); !os.IsNotExist(err) {
		t.Error("work/ not removed")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("cache older than every kept run not removed")
	}
}

func TestPruneNeverFollowsEvidenceRunIDs(t *testing.T) {
	parent := t.TempDir()
	victim := filepath.Join(parent, "victim")
	os.MkdirAll(victim, 0o755)
	s, _ := Open(filepath.Join(parent, "store"))
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("run_20261205T00000%dZ_aa", i)
		save(t, s, id, t0.Add(time.Duration(i)*time.Minute), evidence.RunKey{}, evidence.StatusComplete)
	}
	// Two bundles whose content lies about their ID: one points outside the
	// store, one has none.
	for i, body := range []string{`{"run_id":"../../victim","started_at":"2020-01-01T00:00:00Z"}`, `{"started_at":"2020-01-01T00:00:00Z"}`} {
		dir := s.RunDir(fmt.Sprintf("run_20200101T00000%dZ_bb", i))
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, EvidenceFile), []byte(body), 0o644)
	}
	if err := s.Prune(2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("prune deleted a directory outside the store: %v", err)
	}
	if _, err := os.Stat(s.RunDir("run_20261205T000002Z_aa")); err != nil {
		t.Fatalf("prune deleted the newest run: %v", err)
	}
	if e, err := s.Load("run_20200101T000000Z_bb"); err == nil {
		t.Errorf("Load accepted a bundle whose run_id is %q", e.RunID)
	}
}

func TestFreeRunIDStopsOnErrors(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "store"))
	if err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(s.Dir, "runs")
	if err := os.MkdirAll(filepath.Join(runs, "run_x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if id, err := s.FreeRunID("run_x"); err != nil || id != "run_x_2" {
		t.Fatalf("FreeRunID = %q, %v; want run_x_2", id, err)
	}
	if err := os.Chmod(runs, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(runs, 0o755) })
	done := make(chan error, 1)
	go func() { _, err := s.FreeRunID("run_x"); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("FreeRunID on an unreadable store returned no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("FreeRunID loops on an unreadable store")
	}
}

func TestOpenRefusesSymlinks(t *testing.T) {
	for _, sub := range []string{"", "runs", "snapshots", "cache", "lock"} {
		root := t.TempDir()
		dir := filepath.Join(root, ".trysquare")
		outside := t.TempDir()
		link := filepath.Join(dir, sub)
		if sub == "" {
			link = dir
		} else if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir); err == nil {
			t.Errorf("Open accepted a symlinked %q", sub)
		}
	}
}

// Run files are read only when they are regular files in a real run
// directory, so a planted symlink cannot make trysquare print another file.
func TestReadRunFileRefusesSymlinks(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), ".trysquare"))
	if err != nil {
		t.Fatal(err)
	}
	id := "run_20261205T181203Z_9b7e"
	if err := os.MkdirAll(s.RunDir(id), 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(s.RunDir(id), "report.md")); err != nil {
		t.Fatal(err)
	}
	if b, err := s.ReadRunFile(id, "report.md"); err == nil {
		t.Fatalf("read %q through a symlink", b)
	}
	if err := os.WriteFile(filepath.Join(s.RunDir(id), "ok.md"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := s.ReadRunFile(id, "ok.md"); err != nil || string(b) != "ok" {
		t.Fatalf("ReadRunFile(ok.md) = %q, %v", b, err)
	}
	if _, err := s.ReadRunFile("../x", "ok.md"); err == nil {
		t.Fatal("accepted a bad run id")
	}
}
