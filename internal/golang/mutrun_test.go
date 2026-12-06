package golang

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/gotool"
	"github.com/ravistakumar/trysquare/internal/procx"
	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func recorded(t *testing.T, name string) []gotool.Event {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "gotool", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var evs []gotool.Event
	if err := gotool.ParseEvents(f, func(e gotool.Event) { evs = append(evs, e) }); err != nil {
		t.Fatal(err)
	}
	return evs
}

func TestClassify(t *testing.T) {
	cases := []struct {
		file, pkg string
		res       procx.Result
		stderr    string
		status    evidence.MutantStatus
		killedBy  []string
	}{
		{"pass.jsonl", "example.com/rec/pass", procx.Result{}, "", evidence.Survived, nil},
		{"fail.jsonl", "example.com/rec/fail", procx.Result{ExitCode: 1}, "", evidence.Killed, []string{"TestA"}},
		{"panics.jsonl", "example.com/rec/panics", procx.Result{ExitCode: 1}, "", evidence.Killed, []string{"TestPanic"}},
		{"timeout.jsonl", "example.com/rec/timeout", procx.Result{ExitCode: 1}, "", evidence.Timeout, nil},
		{"build_fail.jsonl", "example.com/rec/buildfail", procx.Result{ExitCode: 1}, "", evidence.CompileError, nil},
		{"build_fail_text.txt", "example.com/rec/old", procx.Result{ExitCode: 1}, "", evidence.CompileError, nil},
		{"pass.jsonl", "example.com/rec/pass", procx.Result{ExitCode: -1, Killed: true}, "", evidence.Timeout, nil},
		{"no_tests.jsonl", "example.com/rec/notests", procx.Result{}, "", evidence.ToolError, nil},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			st, _, by := Classify(c.pkg, recorded(t, c.file), c.res, []byte(c.stderr))
			if st != c.status {
				t.Fatalf("status %s, want %s", st, c.status)
			}
			if c.killedBy != nil && strings.Join(by, ",") != strings.Join(c.killedBy, ",") {
				t.Fatalf("killed by %v, want %v", by, c.killedBy)
			}
		})
	}
	// A go command error that is not JSON at all.
	evs := []gotool.Event{{Action: "text", Output: "go: invalid overlay file: open /x: no such file"}}
	st, reason, _ := Classify("example.com/p", evs, procx.Result{ExitCode: 1}, []byte("go: invalid overlay file: open /x: no such file\n"))
	if st != evidence.ToolError || !strings.Contains(reason, "invalid overlay") {
		t.Fatalf("got %s %q, want tool_error naming the go error", st, reason)
	}
	// A package that exits with failure but no failing test.
	evs = []gotool.Event{
		{Action: "start", Package: "example.com/p"},
		{Action: "output", Package: "example.com/p", Output: "FAIL\texample.com/p\t0.01s\n"},
		{Action: "fail", Package: "example.com/p", Elapsed: 0.01},
	}
	st, _, by := Classify("example.com/p", evs, procx.Result{ExitCode: 1}, nil)
	if st != evidence.Killed || len(by) != 1 || by[0] != "(package exited with failure)" {
		t.Fatalf("got %s %v", st, by)
	}
}

// mutationRepo is a module with a weakly tested comparison, a loop whose
// mutant never ends, and optionally a package that does not build.
func mutationRepo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/mut")
	r.Write(t, "weak/weak.go", "package weak\n\nfunc AtLeast(x, min int) bool {\n\treturn x >= min\n}\n")
	r.Write(t, "weak/weak_test.go", "package weak\n\nimport \"testing\"\n\nfunc TestAtLeast(t *testing.T) {\n\tif !AtLeast(5, 1) || AtLeast(0, 1) {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n")
	r.Write(t, "trysqloop/loop.go", "package trysqloop\n\nfunc Count(n int) int {\n\ti := 0\n\tfor i < n {\n\t\ti++\n\t}\n\treturn i\n}\n")
	r.Write(t, "trysqloop/loop_test.go", "package trysqloop\n\nimport \"testing\"\n\nfunc TestCount(t *testing.T) {\n\tif Count(3) != 3 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n")
	r.Commit(t, "base")
	return r
}

func change(path string, lines ...int) evidence.FileChange {
	fc := evidence.FileChange{Path: path, Status: evidence.StatusModified}
	for _, l := range lines {
		fc.Added = append(fc.Added, evidence.LineRange{Start: l, End: l})
	}
	return fc
}

func mutant(m *evidence.Mutation, path string, line int) *evidence.Mutant {
	for i := range m.Mutants {
		if m.Mutants[i].Path == path && m.Mutants[i].Line == line {
			return &m.Mutants[i]
		}
	}
	return nil
}

func TestRunMutation(t *testing.T) {
	r := mutationRepo(t)
	r.Write(t, "broken/broken.go", "package broken\n\nfunc F(a int) bool {\n\treturn a > undefinedVar\n}\n")
	r.Write(t, "broken/broken_test.go", "package broken\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { F(1) }\n")
	ws := loadWS(t, r.Dir)
	in := MutationInput{
		WS: ws,
		Changes: evidence.ChangeSet{Files: []evidence.FileChange{
			change("weak/weak.go", 4), change("trysqloop/loop.go", 6), change("broken/broken.go", 4),
		}},
		Order:     []string{"weak/weak.go", "trysqloop/loop.go", "broken/broken.go"},
		MaxPerRun: 40,
		WorkDir:   t.TempDir(),
		Deadline:  time.Now().Add(5 * time.Minute),
	}
	start := time.Now()
	m, cov, err := RunMutation(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.ToolErrors) != 0 {
		t.Fatalf("tool errors (the canary failed?): %v", m.ToolErrors)
	}
	weak := mutant(m, "weak/weak.go", 4)
	if weak == nil || weak.Status != evidence.Survived || weak.Original != ">=" || weak.Replacement != ">" {
		t.Fatalf("weak mutant = %+v, want the >= mutant to survive", weak)
	}
	if weak.TestsRun != 1 || weak.Snippet != "\treturn x >= min" || weak.Hint == "" || weak.Package != "example.com/mut/weak" {
		t.Errorf("weak mutant details: %+v", weak)
	}
	loop := mutant(m, "trysqloop/loop.go", 6)
	if loop == nil || loop.Status != evidence.Timeout {
		t.Fatalf("loop mutant = %+v, want timeout", loop)
	}
	if time.Since(start) > 60*time.Second {
		t.Errorf("mutation took %s", time.Since(start))
	}
	out, err := exec.Command("pgrep", "-f", "trysqloop.test").Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		t.Errorf("leftover test process: %s", out)
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		// pgrep found nothing: no process was left behind.
	default:
		t.Logf("cannot list processes here (%v); the process-group kill is covered by procx's tests", err)
	}
	broken := mutant(m, "broken/broken.go", 4)
	if broken == nil || broken.Status != evidence.NotRun || !strings.Contains(broken.Reason, "does not build") {
		t.Fatalf("broken mutant = %+v, want not_run because the package does not build", broken)
	}
	if !m.Complete || m.Counts[evidence.Survived] != 1 || m.Counts[evidence.Timeout] != 1 || m.Score == nil || *m.Score != 0.5 {
		t.Errorf("counts %v score %v complete %v", m.Counts, m.Score, m.Complete)
	}
	var weakCov *evidence.FileCoverage
	for i := range cov {
		if cov[i].Path == "weak/weak.go" {
			weakCov = &cov[i]
		}
	}
	if weakCov == nil || !weakCov.Measured || weakCov.ChangedLines != 1 || weakCov.CoveredLines != 1 {
		t.Errorf("weak coverage %+v", weakCov)
	}
}

func TestRunMutationUncoveredAndLimit(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/lim")
	r.Write(t, "lim.go", "package lim\n\nfunc A(x int) int {\n\tx = x + 1\n\tx = x * 2\n\tx = x - 3\n\treturn x\n}\n\nfunc Never(x int) bool {\n\treturn x < 3\n}\n")
	r.Write(t, "lim_test.go", "package lim\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {\n\tif A(1) != 1 {\n\t\tt.Fatal(A(1))\n\t}\n}\n")
	r.Commit(t, "base")
	ws := loadWS(t, r.Dir)
	m, cov, err := RunMutation(context.Background(), MutationInput{
		WS:        ws,
		Changes:   evidence.ChangeSet{Files: []evidence.FileChange{change("lim.go", 4, 5, 6, 11)}},
		Order:     []string{"lim.go"},
		MaxPerRun: 2,
		WorkDir:   t.TempDir(),
		Deadline:  time.Now().Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := mutant(m, "lim.go", 11); got == nil || got.Status != evidence.NoCoverage {
		t.Fatalf("uncovered line mutant = %+v, want no_coverage", got)
	}
	if m.Counts[evidence.Killed] != 2 || m.Counts[evidence.NotRun] != 1 || m.Counts[evidence.NoCoverage] != 1 {
		t.Fatalf("counts %v, want 2 killed, 1 not run, 1 no coverage", m.Counts)
	}
	if len(cov) != 1 || cov[0].ChangedLines != 4 || cov[0].CoveredLines != 3 || len(cov[0].Uncovered) != 1 || cov[0].Uncovered[0].Start != 11 {
		t.Fatalf("coverage %+v", cov)
	}
}

func TestRunMutationPrefersPreviousSurvivors(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/pref")
	r.Write(t, "p.go", "package pref\n\nfunc A(x int) int {\n\tx = x + 1\n\tx = x * 2\n\treturn x\n}\n")
	r.Write(t, "p_test.go", "package pref\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { _ = A(1) }\n")
	r.Commit(t, "base")
	ws := loadWS(t, r.Dir)
	in := MutationInput{WS: ws, Changes: evidence.ChangeSet{Files: []evidence.FileChange{change("p.go", 4, 5)}},
		Order: []string{"p.go"}, MaxPerRun: 1, WorkDir: t.TempDir(), Deadline: time.Now().Add(5 * time.Minute)}
	first, _, err := RunMutation(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	line5 := mutant(first, "p.go", 5)
	if line5 == nil || line5.Status != evidence.NotRun {
		t.Fatalf("line 5 = %+v, want not_run on the first pass", line5)
	}
	in.Prefer = map[string]bool{line5.ID: true}
	in.WorkDir = t.TempDir()
	second, _, err := RunMutation(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if got := mutant(second, "p.go", 5); got == nil || got.Status != evidence.Survived {
		t.Fatalf("preferred mutant = %+v, want it run first (and survive)", got)
	}
}

func TestRunMutationTestRunsGoBuild(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/selfbuild")
	r.Write(t, "s.go", "package selfbuild\n\nfunc Two() int {\n\treturn 1 + 1\n}\n")
	r.Write(t, "s_test.go", "package selfbuild\n\nimport (\n\t\"os/exec\"\n\t\"testing\"\n)\n\nfunc TestBuild(t *testing.T) {\n\tif out, err := exec.Command(\"go\", \"build\", \"-o\", t.TempDir(), \".\").CombinedOutput(); err != nil {\n\t\tt.Log(string(out))\n\t}\n\tif Two() != 2 {\n\t\tt.Fatal(Two())\n\t}\n}\n")
	r.Commit(t, "base")
	// Known limitation: the inner go build does not see the overlay. The run
	// must still classify by the test's own result.
	m, _, err := RunMutation(context.Background(), MutationInput{
		WS: loadWS(t, r.Dir), Changes: evidence.ChangeSet{Files: []evidence.FileChange{change("s.go", 4)}},
		Order: []string{"s.go"}, MaxPerRun: 40, WorkDir: t.TempDir(), Deadline: time.Now().Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := mutant(m, "s.go", 4); got == nil || got.Status != evidence.Killed {
		t.Fatalf("got %+v, want killed", got)
	}
}
