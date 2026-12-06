package pipeline

import (
	"context"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func TestRiskOnly(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/app")
	r.Write(t, "internal/auth/token.go", "package auth\n\nfunc Valid() bool { return true }\n")
	r.Commit(t, "base")
	r.Write(t, "internal/auth/token.go", "package auth\n\nfunc Valid() bool { return false }\n")

	e, err := Run(context.Background(), Options{RepoDir: r.Dir, RiskOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if e.Risk.Level != evidence.LevelHigh {
		t.Fatalf("got risk %q, want high", e.Risk.Level)
	}
	if len(e.Risk.LookHereFirst) != 1 || e.Risk.LookHereFirst[0].Path != "internal/auth/token.go" {
		t.Fatalf("got look-here-first %+v, want only internal/auth/token.go", e.Risk.LookHereFirst)
	}
	if e.Verdict.Status != evidence.StatusComplete || len(e.Verdict.Reasons) != 1 || e.Verdict.Reasons[0].Code != "risk_only" {
		t.Fatalf("got verdict %+v, want complete with the risk_only reason", e.Verdict)
	}
	if e.Base.Kind != evidence.BaseLocalDefault || e.Schema != evidence.Schema || e.Series != "main" {
		t.Fatalf("got base %+v schema %q series %q", e.Base, e.Schema, e.Series)
	}
}

func TestRiskOnlyIgnore(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "trysquare.yaml", "ignore: [\"vendor/**\"]\n")
	r.Commit(t, "base")
	r.Write(t, "vendor/x/auth.go", "package x\n")
	r.Write(t, "a.go", "package a\n")
	e, err := Run(context.Background(), Options{RepoDir: r.Dir, RiskOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Changes.Files) != 1 || e.Changes.Files[0].Path != "a.go" {
		t.Fatalf("got files %+v, want only a.go", e.Changes.Files)
	}
	if len(e.NotChecked) == 0 {
		t.Fatal("ignored files are not reported in NotChecked")
	}
}

func TestIgnoreNeverHidesConfig(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "trysquare.yaml", "ignore: [\"*.yaml\"]\n")
	r.Commit(t, "base")
	r.Write(t, "trysquare.yaml", "ignore: [\"*.yaml\", \"**\"]\n")
	e, err := Run(context.Background(), Options{RepoDir: r.Dir, RiskOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Changes.Files) != 1 || e.Changes.Files[0].Path != "trysquare.yaml" {
		t.Fatalf("got files %+v, want trysquare.yaml kept despite the ignore pattern", e.Changes.Files)
	}
	if e.Risk.Level != evidence.LevelHigh {
		t.Fatalf("got risk %q, want high for a change to the verification rules", e.Risk.Level)
	}
}

func TestRiskOnlyGoRules(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/app")
	r.Write(t, "store/a.go", "package store\n\nfunc Keep() {}\n\nfunc Moved() {}\n\nfunc Gone() {}\n")
	r.Write(t, "store/b.go", "package store\n")
	r.Commit(t, "base")
	r.Write(t, "store/a.go", "package store\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n\nfunc Keep() {}\n")
	r.Write(t, "store/b.go", "package store\n\nfunc Moved() {}\n")
	e, err := Run(context.Background(), Options{RepoDir: r.Dir, RiskOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range e.Risk.Findings {
		got[f.Kind+" "+f.Reason] = f.Path
	}
	if got["dangerous-import new use of os/exec"] != "store/a.go" {
		t.Errorf("no dangerous-import finding: %v", got)
	}
	if got["exported-api-removed exported API removed: callers may break (Gone)"] != "store/a.go" {
		t.Errorf("Gone not reported removed: %v", got)
	}
	if _, ok := got["exported-api-removed exported API removed: callers may break (Moved)"]; ok {
		t.Errorf("Moved reported removed though it moved to b.go: %v", got)
	}
}
