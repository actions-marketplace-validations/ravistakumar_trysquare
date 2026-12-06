package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/testrepo"
)

const weakTest = `package weak

import "testing"

func TestInRange(t *testing.T) {
	if !InRange(5, 0, 10) {
		t.Fatal("5 is in range")
	}
	if InRange(20, 0, 10) {
		t.Fatal("20 is not in range")
	}
}
`

func TestWeakTestThenStrongTest(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/weak")
	r.Commit(t, "base")
	r.Write(t, "bound.go", "package weak\n\nfunc InRange(x, lo, hi int) bool { return x >= lo && x <= hi }\n")
	r.Write(t, "bound_test.go", weakTest)
	store := filepath.Join(t.TempDir(), "store")

	e1, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store})
	if err != nil {
		t.Fatal(err)
	}
	if e1.Mutation == nil {
		t.Fatal("no mutation section")
	}
	var survivors []evidence.Mutant
	for _, m := range e1.Mutation.Mutants {
		if m.Status == evidence.Survived {
			survivors = append(survivors, m)
		}
	}
	if len(survivors) != 1 {
		t.Fatalf("got %d survivors, want 1: %+v", len(survivors), e1.Mutation.Mutants)
	}
	s := survivors[0]
	if s.Operator != "ROR_BOUNDARY" || s.Original != ">=" || s.Line != 3 || s.Path != "bound.go" {
		t.Fatalf("survivor %+v", s)
	}
	if e1.Verdict.Result != evidence.ResultWarn || !hasReason(e1, "mutants_survived") {
		t.Fatalf("verdict %+v, want warn with mutants_survived", e1.Verdict)
	}
	if hasReason(e1, "mutation_skipped") || e1.Key.Options != "full" {
		t.Errorf("mutation reported as skipped or key wrong: %+v %+v", e1.Verdict.Reasons, e1.Key)
	}
	if len(e1.Coverage) != 1 || e1.Coverage[0].CoveredLines != 1 {
		t.Errorf("coverage %+v", e1.Coverage)
	}
	if len(e1.Risk.LookHereFirst) == 0 || !strings.Contains(strings.Join(e1.Risk.LookHereFirst[0].Reasons, ";"), "surviving mutant") {
		t.Errorf("look here first does not mention the survivor: %+v", e1.Risk.LookHereFirst)
	}
	if _, err := os.Stat(filepath.Join(store, "work", e1.RunID)); !os.IsNotExist(err) {
		t.Errorf("work directory left behind: %v", err)
	}
	md, err := os.ReadFile(filepath.Join(store, "runs", e1.RunID, "report.md"))
	if err != nil || !strings.Contains(string(md), "### Surviving mutants") || !strings.Contains(string(md), "bound.go:3") {
		t.Errorf("report does not show the survivor:\n%s", md)
	}

	r.Write(t, "bound_test.go", strings.Replace(weakTest, "\tif InRange(20", "\tif !InRange(0, 0, 10) {\n\t\tt.Fatal(\"lower bound must be inclusive\")\n\t}\n\tif InRange(20", 1))
	e2, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store})
	if err != nil {
		t.Fatal(err)
	}
	var again *evidence.Mutant
	for i := range e2.Mutation.Mutants {
		if e2.Mutation.Mutants[i].ID == s.ID {
			again = &e2.Mutation.Mutants[i]
		}
	}
	if again == nil || again.Status != evidence.Killed {
		t.Fatalf("mutant %s in run 2 = %+v, want killed", s.ID, again)
	}
	if e2.Verdict.Result != evidence.ResultPass {
		t.Errorf("run 2 verdict %+v, want pass", e2.Verdict)
	}
	if e2.Trend == nil || e2.Trend.PreviousRunID != e1.RunID || len(e2.Trend.Survivors.Fixed) != 1 || e2.Trend.Survivors.Fixed[0] != s.ID {
		t.Fatalf("run 2 trend %+v, want %s fixed since %s", e2.Trend, s.ID, e1.RunID)
	}
	md2, _ := os.ReadFile(filepath.Join(store, "runs", e2.RunID, "report.md"))
	if !strings.Contains(string(md2), "survivors 1 → 0") {
		t.Errorf("report 2 does not show the trend:\n%s", md2)
	}
}

func TestSuppressionAddedInChange(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/sup")
	r.Write(t, "s.go", "package sup\n\nfunc Old(a int) bool {\n\treturn a > 0 // trysquare:ignore legacy\n}\n")
	r.Commit(t, "base")
	r.Write(t, "s.go", "package sup\n\nfunc Old(a int) bool {\n\treturn a > 0 // trysquare:ignore legacy\n}\n\nfunc New(a int) bool {\n\treturn a < 0 // trysquare:ignore clock skew\n}\n")
	e, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: filepath.Join(t.TempDir(), "store")})
	if err != nil {
		t.Fatal(err)
	}
	if e.Mutation == nil || len(e.Mutation.Suppressions) != 1 || !e.Mutation.Suppressions[0].AddedInChange || e.Mutation.Suppressions[0].Reason != "clock skew" {
		t.Fatalf("suppressions %+v", e.Mutation)
	}
	if !hasReason(e, "suppressions_added") {
		t.Fatalf("no suppressions_added reason: %+v", e.Verdict.Reasons)
	}
}

func TestStrykerExportIsOptIn(t *testing.T) {
	const marker = "zz-only-in-full-source"
	for _, stryker := range []bool{false, true} {
		r := testrepo.New(t)
		r.GoModule(t, "example.com/weak")
		r.Commit(t, "base")
		r.Write(t, "bound.go", "package weak\n\nconst note = \""+marker+"\"\n\nfunc InRange(x, lo, hi int) bool { return x >= lo && x <= hi }\n")
		r.Write(t, "bound_test.go", weakTest)
		store := filepath.Join(t.TempDir(), "store")
		e, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store, Stryker: stryker})
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(store, "runs", e.RunID)
		ents, _ := os.ReadDir(dir)
		found := ""
		for _, ent := range ents {
			b, _ := os.ReadFile(filepath.Join(dir, ent.Name()))
			if strings.Contains(string(b), marker) {
				found = ent.Name()
			}
		}
		_, statErr := os.Stat(filepath.Join(dir, "mutation.json"))
		switch {
		case !stryker && (found != "" || statErr == nil):
			t.Errorf("without --stryker: source text in %q, mutation.json stat %v", found, statErr)
		case stryker && found != "mutation.json":
			t.Errorf("with --stryker: source text found in %q, want mutation.json", found)
		case stryker && e.Files["mutation.json"] == "":
			t.Errorf("mutation.json digest not recorded: %v", e.Files)
		}
	}
}

func TestReuseRespectsOptions(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/weak")
	r.Commit(t, "base")
	r.Write(t, "bound.go", "package weak\n\nfunc InRange(x, lo, hi int) bool { return x >= lo && x <= hi }\n")
	r.Write(t, "bound_test.go", weakTest)
	store := filepath.Join(t.TempDir(), "store")
	e1, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store, MaxMutants: 1})
	if err != nil {
		t.Fatal(err)
	}
	e2, err := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store, Stryker: true})
	if err != nil {
		t.Fatal(err)
	}
	if e2.RunID == e1.RunID {
		t.Fatal("a run with other options reused the stored run")
	}
	if _, err := os.Stat(filepath.Join(store, "runs", e2.RunID, "mutation.json")); err != nil {
		t.Errorf("--stryker run wrote no mutation.json: %v", err)
	}
	e3, _ := Run(context.Background(), Options{RepoDir: r.Dir, StoreDir: store, Stryker: true})
	if e3.RunID != e2.RunID {
		t.Error("identical options did not reuse the run")
	}
}
