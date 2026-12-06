package risk

import (
	"reflect"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

func rg(s, e int) evidence.LineRange { return evidence.LineRange{Start: s, End: e} }

func changeSet(paths ...string) evidence.ChangeSet {
	var cs evidence.ChangeSet
	for _, p := range paths {
		cs.Files = append(cs.Files, evidence.FileChange{Path: p, Status: evidence.StatusModified, Added: []evidence.LineRange{rg(3, 9)}, AddedLines: 7})
	}
	return cs
}

func levelOf(t *testing.T, r evidence.Risk, path string) evidence.Level {
	t.Helper()
	for _, f := range r.Files {
		if f.Path == path {
			return f.Level
		}
	}
	t.Fatalf("no file risk for %s in %+v", path, r.Files)
	return ""
}

func kinds(fs []evidence.Finding, path string) []string {
	var out []string
	for _, f := range fs {
		if f.Path == path {
			out = append(out, f.Kind)
		}
	}
	return out
}

func TestAssessPaths(t *testing.T) {
	cs := changeSet("go.mod", "internal/auth/session.go", ".github/workflows/auth.yml", "README.md", "pkg/plain.go")
	fs := AssessPaths(cs, DefaultRules)
	r := Summarize(cs, fs)

	if got := kinds(fs, "go.mod"); !reflect.DeepEqual(got, []string{"dependency-manifest"}) {
		t.Fatalf("go.mod kinds %v, want [dependency-manifest]", got)
	}
	if got := levelOf(t, r, "go.mod"); got != evidence.LevelMedium {
		t.Fatalf("go.mod level %q, want medium", got)
	}
	if got := kinds(fs, "internal/auth/session.go"); !reflect.DeepEqual(got, []string{"security-sensitive"}) {
		t.Fatalf("session.go kinds %v, want [security-sensitive]", got)
	}
	if got := levelOf(t, r, "internal/auth/session.go"); got != evidence.LevelHigh {
		t.Fatalf("session.go level %q, want high", got)
	}
	if got := levelOf(t, r, ".github/workflows/auth.yml"); got != evidence.LevelCritical {
		t.Fatalf("workflow auth.yml level %q, want critical (two high kinds)", got)
	}
	if got := levelOf(t, r, "README.md"); got != evidence.LevelLow {
		t.Fatalf("README level %q, want low", got)
	}
	if got := levelOf(t, r, "pkg/plain.go"); got != evidence.LevelLow {
		t.Fatalf("plain.go level %q, want low", got)
	}
	if r.Level != evidence.LevelCritical {
		t.Fatalf("overall level %q, want critical", r.Level)
	}
}

func TestSummarizeEmpty(t *testing.T) {
	r := Summarize(evidence.ChangeSet{}, nil)
	if r.Level != evidence.LevelLow {
		t.Fatalf("empty change level %q, want low", r.Level)
	}
}

func TestLookHereFirst(t *testing.T) {
	cs := changeSet("internal/auth/session.go", "store/wal.go", "README.md", "pkg/quiet.go")
	r := Summarize(cs, AssessPaths(cs, DefaultRules))
	g := Gaps{
		Survivors: map[string]int{"internal/auth/session.go": 2},
		Uncovered: map[string]int{"store/wal.go": 1},
	}
	got := LookHereFirst(r, cs, g, 5)
	if len(got) != 2 {
		t.Fatalf("got %d entries %+v, want 2 (README and an untouched low file have nothing to look at)", len(got), got)
	}
	if got[0].Path != "internal/auth/session.go" || got[1].Path != "store/wal.go" {
		t.Fatalf("got order %s, %s; want session.go then wal.go", got[0].Path, got[1].Path)
	}
	want0 := []string{"security-sensitive area", "2 surviving mutants"}
	if !reflect.DeepEqual(got[0].Reasons, want0) {
		t.Fatalf("got reasons %q, want %q", got[0].Reasons, want0)
	}
	if !reflect.DeepEqual(got[1].Reasons, []string{"1 changed line not covered by any test"}) {
		t.Fatalf("got reasons %q", got[1].Reasons)
	}
	if got[0].Lines != rg(3, 9) {
		t.Fatalf("got lines %+v, want 3-9", got[0].Lines)
	}
}
