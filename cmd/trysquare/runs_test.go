package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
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
