package golang

import (
	"context"
	"reflect"
	"testing"

	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func workspaceRepo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/w")
	r.Write(t, "a/a.go", "package a\n\nfunc A() int { return 1 }\n")
	r.Write(t, "a/lock_windows.go", "package a\n\nfunc lock() {}\n")
	r.Write(t, "a/testdata/x.txt", "data\n")
	r.Write(t, "b/b.go", "package b\n\nimport \"example.com/w/a\"\n\nfunc B() int { return a.A() }\n")
	r.Write(t, "c/c.go", "package c\n\nfunc C() {}\n")
	r.Write(t, "c/c_test.go", "package c\n\nimport (\n\t\"testing\"\n\n\t\"example.com/w/b\"\n)\n\nfunc TestC(t *testing.T) { _ = b.B() }\n")
	r.Write(t, "d/d.go", "package d\n")
	r.Write(t, "e/e.go", "package e\n")
	r.Write(t, "e/f.go", "package f\n") // two package names: go list reports it
	r.Write(t, "tools/go.mod", "module example.com/tools\n\ngo 1.24\n")
	r.Write(t, "tools/t.go", "package tools\n")
	return r
}

func importPaths(ps []*Package) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.ImportPath)
	}
	return out
}

func loadWS(t *testing.T, dir string) *Workspace {
	t.Helper()
	ws, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return ws
}

func TestImpacted(t *testing.T) {
	ws := loadWS(t, workspaceRepo(t).Dir)
	for _, c := range []struct {
		changed []string
		want    []string
	}{
		{[]string{"a/a.go"}, []string{"example.com/w/a", "example.com/w/b", "example.com/w/c"}},
		{[]string{"a/testdata/x.txt"}, []string{"example.com/w/a", "example.com/w/b", "example.com/w/c"}},
		{[]string{"d/d.go"}, []string{"example.com/w/d"}},
		{[]string{"README.md"}, nil},
	} {
		if got := importPaths(ws.Impacted(c.changed)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Impacted(%v) = %v, want %v", c.changed, got, c.want)
		}
	}
}

func TestLoadDetails(t *testing.T) {
	ws := loadWS(t, workspaceRepo(t).Dir)
	tools := ws.PackageOf("tools/t.go")
	if tools == nil || tools.ModuleDir != "tools" || tools.ImportPath != "example.com/tools" {
		t.Fatalf("got %+v for tools/t.go, want the nested module's package", tools)
	}
	a := ws.PackageOf("a/a.go")
	if a == nil || a.ModuleDir != "." || a.Dir != "a" {
		t.Fatalf("got %+v for a/a.go", a)
	}
	if !reflect.DeepEqual(a.IgnoredGoFiles, []string{"lock_windows.go"}) {
		t.Fatalf("got ignored files %v, want [lock_windows.go]", a.IgnoredGoFiles)
	}
	e := ws.PackageOf("e/e.go")
	if e == nil || e.Error == "" {
		t.Fatalf("got %+v for the broken package, want its error recorded", e)
	}
	if got := importPaths(ws.Impacted([]string{"go.mod"})); len(got) != 5 {
		t.Fatalf("a go.mod change impacts %v, want every package of the root module (5)", got)
	}
}

func TestLoadNoModule(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "README.md", "x\n")
	if ws := loadWS(t, r.Dir); len(ws.Packages) != 0 {
		t.Fatalf("got %d packages, want 0", len(ws.Packages))
	}
}
