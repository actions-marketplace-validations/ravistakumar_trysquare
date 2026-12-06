package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/store"
	"github.com/ravistakumar/trysquare/internal/testrepo"
	"github.com/ravistakumar/trysquare/internal/version"
)

const calcTest = `package calc

import "testing"

func TestAdd(t *testing.T) {
	if Add(2, 3) != 5 {
		t.Fatal("Add(2, 3) != 5")
	}
}
`

func calcRepo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/calc")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a + b }\n")
	r.Write(t, "calc_test.go", calcTest)
	return r
}

func verify(t *testing.T, r *testrepo.Repo) *evidence.Evidence {
	t.Helper()
	e, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: filepath.Join(t.TempDir(), "store"), NoMutation: true})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func hasReason(e *evidence.Evidence, code string) bool {
	for _, r := range e.Verdict.Reasons {
		if r.Code == code {
			return true
		}
	}
	return false
}

func TestVerifyRegression(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a - b }\n")
	e := verify(t, r)
	if e.Verdict.Result != evidence.ResultFail || !hasReason(e, "tests_newly_failing") {
		t.Fatalf("verdict %+v, want fail with tests_newly_failing", e.Verdict)
	}
	want := []evidence.TestRef{{Package: "example.com/calc", Test: "TestAdd"}}
	if e.Suite == nil || !reflect.DeepEqual(e.Suite.NewlyFailing, want) {
		t.Fatalf("suite %+v, want NewlyFailing %v", e.Suite, want)
	}
	if !hasReason(e, "mutation_skipped") {
		t.Errorf("no mutation_skipped reason: %+v", e.Verdict.Reasons)
	}
	if e.RunID == "" || e.Head.Fingerprint == "" || e.Key.BaseSHA != e.Base.SHA || e.Key.Options != "nomut" {
		t.Errorf("run identity incomplete: id %q key %+v head %+v", e.RunID, e.Key, e.Head)
	}
	if e.Tool.Version != version.String() || !strings.HasPrefix(e.Tool.GitVersion, "git version ") {
		t.Errorf("tool versions not recorded: %+v", e.Tool)
	}
	for _, f := range []string{"evidence.json", "report.md", "base-tests.json", "head-tests.json"} {
		if f != "evidence.json" && e.Files[f] == "" {
			t.Errorf("bundle lacks %s digest: %v", f, e.Files)
		}
	}
}

func TestVerifyNoCommits(t *testing.T) {
	r := calcRepo(t)
	e := verify(t, r)
	if e.Base.Kind != evidence.BaseEmpty || !hasReason(e, "no_base") || e.Verdict.Result != evidence.ResultPass {
		t.Fatalf("base %+v verdict %+v, want empty base, no_base, pass", e.Base, e.Verdict)
	}
	if e.Suite == nil || e.Suite.HeadPassing != 1 {
		t.Fatalf("suite %+v, want one passing test", e.Suite)
	}
	if _, ok := e.Files["base-tests.json"]; ok {
		t.Errorf("a base suite was saved with no base")
	}
}

func TestVerifyBuildBroken(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a + }\n")
	e := verify(t, r)
	if e.Verdict.Result != evidence.ResultFail || !hasReason(e, "build_broken") {
		t.Fatalf("verdict %+v, want fail with build_broken", e.Verdict)
	}
}

func TestVerifyReusesBaseCache(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return b + a }\n")
	store := filepath.Join(t.TempDir(), "store")
	for i := 0; i < 2; i++ {
		if _, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store, NoMutation: true}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(store, "cache"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache holds %d entries (%v), want 1", len(entries), err)
	}
}

func TestVerifyFlagsWeakenedTest(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/calc")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a + b }\n")
	r.Write(t, "calc_test.go", "package calc\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"2+3\")\n\t}\n\tif Add(0, 0) != 0 {\n\t\tt.Fatal(\"0+0\")\n\t}\n}\n")
	r.Write(t, "testdata/golden.txt", "5\n")
	r.Commit(t, "base")
	r.Write(t, "calc_test.go", "package calc\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"2+3\")\n\t}\n}\n")
	r.Write(t, "testdata/golden.txt", "6\n")
	e := verify(t, r)
	got := map[evidence.EditKind]bool{}
	for _, ed := range e.TestEdits {
		got[ed.Kind] = true
	}
	if !got[evidence.EditAssertionsReduced] || !got[evidence.EditTestdataChanged] || len(e.TestEdits) != 2 {
		t.Fatalf("test edits %+v", e.TestEdits)
	}
	if !hasReason(e, "test_edits") || e.Verdict.Result != evidence.ResultWarn {
		t.Fatalf("verdict %+v, want warn with test_edits", e.Verdict)
	}
}

func TestVerifyReusesUnchangedTree(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\n// Add adds.\nfunc Add(a, b int) int { return a + b }\n")
	store := filepath.Join(t.TempDir(), "store")
	e1, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store, NoMutation: true})
	if err != nil {
		t.Fatal(err)
	}
	var stages []string
	e2, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store, NoMutation: true,
		Progress: func(p Progress) { stages = append(stages, p.Stage+":"+p.Message) }})
	if err != nil {
		t.Fatal(err)
	}
	if e2.RunID != e1.RunID {
		t.Fatalf("unchanged tree verified again: %s then %s", e1.RunID, e2.RunID)
	}
	if !slices.Contains(stages, "reuse:reused run "+e1.RunID) {
		t.Errorf("no reuse progress: %v", stages)
	}
	for _, s := range stages {
		if strings.HasPrefix(s, "tests-") {
			t.Errorf("tests ran on a reused tree: %v", stages)
			break
		}
	}
	r.Write(t, "calc.go", "package calc\n\n// Add adds two ints.\nfunc Add(a, b int) int { return a + b }\n")
	e3, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store, NoMutation: true})
	if err != nil {
		t.Fatal(err)
	}
	if e3.RunID == e1.RunID {
		t.Error("a changed tree reused the old run")
	}
}

func TestVerifyStaleWhenTreeChangesDuringRun(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\n// Add adds.\nfunc Add(a, b int) int { return a + b }\n")
	edited := false
	e, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: filepath.Join(t.TempDir(), "store"), NoMutation: true,
		Progress: func(p Progress) {
			if p.Stage == "tests-head" && !edited {
				edited = true
				r.Write(t, "notes.txt", "edited during the run\n")
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	if e.Verdict.Status != evidence.StatusStale || !hasReason(e, "stale") || e.Verdict.Result == evidence.ResultPass {
		t.Fatalf("verdict %+v, want stale with a stale reason and not pass", e.Verdict)
	}
}

func TestVerifyStaleWhenTreeUnreadableAtEnd(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\n// Add adds.\nfunc Add(a, b int) int { return a + b }\n")
	calc := filepath.Join(r.Dir, "calc.go")
	t.Cleanup(func() { _ = os.Chmod(calc, 0o644) })
	locked := false
	e, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: filepath.Join(t.TempDir(), "store"), NoMutation: true,
		Progress: func(p Progress) {
			if p.Stage == "tests-head" && !locked {
				locked = true
				if err := os.Chmod(calc, 0); err != nil {
					t.Error(err)
				}
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	if e.Verdict.Status != evidence.StatusStale || !hasReason(e, "stale") {
		t.Fatalf("verdict %+v: a tree that could not be read again must not count as unchanged", e.Verdict)
	}
}

func TestVerifySameSecondRunsGetDistinctIDs(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\n// Add adds.\nfunc Add(a, b int) int { return a + b }\n")
	dir := filepath.Join(t.TempDir(), "store")
	now := func() time.Time { return time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC) }
	e1, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: dir, NoMutation: true, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	e2, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: dir, MaxMutants: 1, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if e1.RunID == e2.RunID {
		t.Fatalf("two different runs share the ID %s", e1.RunID)
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []*evidence.Evidence{e1, e2} {
		got, err := st.Load(e.RunID)
		if err != nil || got.Key != e.Key {
			t.Fatalf("Load(%s) = key %+v, %v; want %+v", e.RunID, got, err, e.Key)
		}
	}
}

func TestVerifyWaitingForLockReadsTheTreeItRuns(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\n// T2\nfunc Add(a, b int) int { return a + b }\n")
	dir := filepath.Join(t.TempDir(), "store")
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := st.Lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan *evidence.Evidence, 1)
	go func() {
		e, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: dir, NoMutation: true})
		if err != nil {
			t.Error(err)
		}
		done <- e
	}()
	time.Sleep(500 * time.Millisecond) // the run is waiting for the lock
	r.Write(t, "calc.go", "package calc\n\n// T3\n\n\n// more\nfunc Add(a, b int) int { return a + b }\n")
	unlock()
	e := <-done
	if e == nil {
		t.FailNow()
	}
	var added []evidence.LineRange
	for _, f := range e.Changes.Files {
		if f.Path == "calc.go" {
			added = f.Added
		}
	}
	if want := []evidence.LineRange{{Start: 3, End: 6}}; !reflect.DeepEqual(added, want) {
		t.Fatalf("change set %v describes an older tree; want %v (fingerprint %s)", added, want, e.Head.Fingerprint)
	}
}

func TestStoreInsideRepoNeverInChangeSet(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\n// Add adds.\nfunc Add(a, b int) int { return a + b }\n")
	// A CI cache restores runs without the store's own .gitignore.
	r.Write(t, ".trysquare/runs/run_20261205T000000Z_aa/report.md", "## old report\n")
	for _, riskOnly := range []bool{true, false} {
		e, err := Run(context.Background(), Options{RepoDir: r.Dir, NoMutation: true, RiskOnly: riskOnly})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range e.Changes.Files {
			if strings.HasPrefix(f.Path, ".trysquare/") {
				t.Errorf("riskOnly=%v: store file in the change set: %s", riskOnly, f.Path)
			}
		}
	}
}

func TestVerifyBrokenOnBothSidesIsNotAPass(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/emb")
	r.Write(t, "emb.go", "package emb\n\nimport _ \"embed\"\n\n//go:embed missing.txt\nvar s string\n\nfunc S() string { return s }\n")
	r.Write(t, "emb_test.go", "package emb\n\nimport \"testing\"\n\nfunc TestS(t *testing.T) { _ = S() }\n")
	r.Commit(t, "base")
	r.Write(t, "emb.go", "package emb\n\nimport _ \"embed\"\n\n//go:embed missing.txt\nvar s string\n\nfunc S() string { return s }\n\nfunc T(x int) bool { return x > 0 }\n")
	e, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: filepath.Join(t.TempDir(), "store")})
	if err != nil {
		t.Fatal(err)
	}
	if e.Verdict.Result == evidence.ResultPass || !hasReason(e, "build_broken_both") || !hasReason(e, "not_evaluated") {
		t.Fatalf("verdict %+v, want warn with build_broken_both and not_evaluated", e.Verdict)
	}
}

// A store given as a relative path (trysquare verify --store ../runs) means
// relative to where trysquare was started, and tests still run.
func TestRelativeStoreDirRunsTests(t *testing.T) {
	r := calcRepo(t)
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return b + a }\n")
	t.Chdir(r.Dir)
	e, err := Run(context.Background(), Options{RepoDir: ".", StoreDir: filepath.Join("..", filepath.Base(r.Dir)+"-store"), NoMutation: true})
	if err != nil {
		t.Fatal(err)
	}
	if e.Suite == nil || e.Suite.HeadTests == 0 {
		t.Fatalf("got no head test results with a relative store; suite %+v, not checked %v", e.Suite, e.NotChecked)
	}
}

// A test the change adds that asserts nothing is reported, with or without
// a base commit.
func TestVerifyFlagsNewTestWithoutAssertions(t *testing.T) {
	hollow := "package calc\n\nimport \"testing\"\n\nfunc TestAddRuns(t *testing.T) {\n\tt.Log(Add(1, 2))\n}\n"
	for _, withBase := range []bool{true, false} {
		r := calcRepo(t)
		if withBase {
			r.Commit(t, "base")
		}
		r.Write(t, "more_test.go", hollow)
		e := verify(t, r)
		want := []evidence.TestAt{{Path: "more_test.go", Test: "TestAddRuns", Line: 5}}
		if !reflect.DeepEqual(e.Unasserted, want) {
			t.Fatalf("base %v: unasserted %+v, want %+v", withBase, e.Unasserted, want)
		}
		if !hasReason(e, "tests_without_assertions") || e.Verdict.Result != evidence.ResultWarn {
			t.Fatalf("base %v: verdict %+v, want warn with tests_without_assertions", withBase, e.Verdict)
		}
	}
}
