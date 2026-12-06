package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func TestReportAndRuns(t *testing.T) {
	r := regressionRepo(t)
	store := filepath.Join(t.TempDir(), "store")
	var out, errb bytes.Buffer
	if code := run([]string{"verify", "--no-mutation", "--repo", r.Dir, "--store", store}, &out, &errb); code != exitFail {
		t.Fatalf("verify exit %d: %s", code, errb.String())
	}
	verifyOut := out.String()

	out.Reset()
	if code := run([]string{"report", "--repo", r.Dir, "--store", store}, &out, &errb); code != exitOK {
		t.Fatalf("report exit %d: %s", code, errb.String())
	}
	if out.String() != verifyOut {
		t.Errorf("report differs from what verify printed:\n%s", out.String())
	}

	out.Reset()
	if code := run([]string{"report", "--store", store, "--repo", r.Dir, "--format", "json", "--run", "latest"}, &out, &errb); code != exitOK {
		t.Fatalf("report json exit %d: %s", code, errb.String())
	}
	var e struct {
		RunID   string                  `json:"run_id"`
		Verdict struct{ Result string } `json:"verdict"`
	}
	if err := json.Unmarshal(out.Bytes(), &e); err != nil || e.Verdict.Result != "fail" {
		t.Fatalf("report json %v: %s", err, out.String())
	}

	out.Reset()
	if code := run([]string{"runs", "--repo", r.Dir, "--store", store}, &out, &errb); code != exitOK {
		t.Fatalf("runs exit %d: %s", code, errb.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], e.RunID) || !strings.Contains(lines[0], "fail") || !strings.Contains(lines[0], "complete") {
		t.Fatalf("runs output:\n%s", out.String())
	}

	if code := run([]string{"report", "--store", store, "--repo", r.Dir, "--run", "../etc"}, &out, &errb); code != exitToolError {
		t.Errorf("report accepted a bad run id: exit %d", code)
	}
	if code := run([]string{"report", "--store", store, "--repo", r.Dir, "--format", "xml"}, &out, &errb); code != exitToolError {
		t.Errorf("report accepted --format xml: exit %d", code)
	}
}

func TestSurvivorsLabel(t *testing.T) {
	for _, c := range []struct {
		n    int
		want string
	}{{0, "0 survivors"}, {1, "1 survivor"}, {2, "2 survivors"}} {
		if got := survivorsLabel(c.n); got != c.want {
			t.Errorf("survivorsLabel(%d): got %q, want %q", c.n, got, c.want)
		}
	}
}

// runs reports survivors for a run that did mutation testing.
func TestRunsListsSurvivors(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "go.mod", "module example.com/shop\n\ngo 1.25\n")
	r.Write(t, "shop.go", "package shop\n\nfunc AtLeast(n, min int) bool { return false }\n")
	r.Commit(t, "base")
	r.Write(t, "shop.go", "package shop\n\nfunc AtLeast(n, min int) bool {\n\treturn n >= min\n}\n")
	r.Write(t, "shop_test.go", "package shop\n\nimport \"testing\"\n\nfunc TestAtLeast(t *testing.T) {\n\tif !AtLeast(5, 3) || AtLeast(1, 3) {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	store := filepath.Join(t.TempDir(), "store")
	var out, errb bytes.Buffer
	if code := run([]string{"verify", "--repo", r.Dir, "--store", store}, &out, &errb); code != exitOK {
		t.Fatalf("verify exit %d: %s", code, errb.String())
	}
	out.Reset()
	if code := run([]string{"runs", "--repo", r.Dir, "--store", store}, &out, &errb); code != exitOK {
		t.Fatalf("runs exit %d: %s", code, errb.String())
	}
	if got := strings.TrimSpace(out.String()); !strings.HasSuffix(got, "warn  complete  1 survivor") {
		t.Fatalf("runs: got %q, want it to end with %q", got, "warn  complete  1 survivor")
	}
}

func TestReportUnknownRunSaysWhatToDo(t *testing.T) {
	r := regressionRepo(t)
	store := filepath.Join(t.TempDir(), "store")
	var out, errb bytes.Buffer
	run([]string{"verify", "--no-mutation", "--repo", r.Dir, "--store", store}, &out, &errb)
	errb.Reset()
	if code := run([]string{"report", "--store", store, "--repo", r.Dir, "--run", "run_x"}, &out, &errb); code != exitToolError {
		t.Fatalf("exit %d, want %d", code, exitToolError)
	}
	if got := errb.String(); !strings.Contains(got, "no run run_x") || !strings.Contains(got, "trysquare runs") || strings.Contains(got, "no such file") {
		t.Errorf("stderr %q, want it to name the run and point at trysquare runs", got)
	}
}

func TestReportDoesNotFollowSymlinks(t *testing.T) {
	r := regressionRepo(t)
	store := filepath.Join(t.TempDir(), "store")
	var out, errb bytes.Buffer
	run([]string{"verify", "--no-mutation", "--repo", r.Dir, "--store", store}, &out, &errb)
	entries, _ := os.ReadDir(filepath.Join(store, "runs"))
	if len(entries) != 1 {
		t.Fatalf("runs: %v", entries)
	}
	report := filepath.Join(store, "runs", entries[0].Name(), "report.md")
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("SECRET-TOKEN"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(report); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, report); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	run([]string{"report", "--repo", r.Dir, "--store", store}, &out, &errb)
	if strings.Contains(out.String(), "SECRET-TOKEN") {
		t.Fatalf("report printed the symlink target:\n%s", out.String())
	}
}
