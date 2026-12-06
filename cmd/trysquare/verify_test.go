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

func regressionRepo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/calc")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a + b }\n")
	r.Write(t, "calc_test.go", "package calc\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	r.Commit(t, "base")
	r.Write(t, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a - b }\n")
	return r
}

func TestVerifyNoMutationRegression(t *testing.T) {
	r := regressionRepo(t)
	before := r.Git(t, "status", "--porcelain", "--untracked-files=all")
	summaryFile := filepath.Join(t.TempDir(), "summary.md")
	var out, errb bytes.Buffer
	code := run([]string{"verify", "--no-mutation", "--repo", r.Dir, "--summary-file", summaryFile}, &out, &errb)
	if code != exitFail {
		t.Fatalf("exit %d, want %d; stderr:\n%s", code, exitFail, errb.String())
	}
	if !strings.Contains(out.String(), "## trysquare: fail") {
		t.Fatalf("stdout lacks the fail heading:\n%s", out.String())
	}
	if !strings.Contains(errb.String(), "tests-head") {
		t.Errorf("no progress on stderr:\n%s", errb.String())
	}
	if after := r.Git(t, "status", "--porcelain", "--untracked-files=all"); after != before {
		t.Fatalf("git status changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	b, err := os.ReadFile(summaryFile)
	if err != nil || !strings.Contains(string(b), "## trysquare: fail") {
		t.Fatalf("summary file = %q, %v", b, err)
	}
}

func TestVerifyJSON(t *testing.T) {
	r := regressionRepo(t)
	var out, errb bytes.Buffer
	code := run([]string{"verify", "--no-mutation", "--json", "--repo", r.Dir, "--store", filepath.Join(t.TempDir(), "s")}, &out, &errb)
	if code != exitFail {
		t.Fatalf("exit %d; stderr:\n%s", code, errb.String())
	}
	var s struct {
		Verdict    string `json:"verdict"`
		ReportPath string `json:"report_path"`
		Next       string `json:"next"`
	}
	if err := json.Unmarshal(out.Bytes(), &s); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out.String())
	}
	if s.Verdict != "fail" || s.Next == "" {
		t.Fatalf("summary %+v", s)
	}
	if _, err := os.Stat(s.ReportPath); err != nil {
		t.Fatalf("report_path %q: %v", s.ReportPath, err)
	}
}

func TestVerifyBadFlag(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"verify", "--nope"}, &out, &errb); code != exitToolError {
		t.Fatalf("exit %d, want %d", code, exitToolError)
	}
}

// Code in the JSON output reads as code: "<", not "<".
func TestVerifyJSONKeepsCodeReadable(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/cmp")
	r.Write(t, "cmp.go", "package cmp\n")
	r.Commit(t, "base")
	r.Write(t, "cmp.go", "package cmp\n\nfunc Less(a, b int) bool {\n\treturn a < b\n}\n")
	r.Write(t, "cmp_test.go", "package cmp\n\nimport \"testing\"\n\nfunc TestLess(t *testing.T) {\n\tif !Less(1, 2) {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	var out, errb bytes.Buffer
	code := run([]string{"verify", "--json", "--repo", r.Dir, "--store", filepath.Join(t.TempDir(), "s")}, &out, &errb)
	if code != exitOK {
		t.Fatalf("exit %d; stderr:\n%s", code, errb.String())
	}
	if strings.Contains(out.String(), "\\u003c") || !strings.Contains(out.String(), "a <= b") {
		t.Fatalf("JSON escapes code or lacks the survivor:\n%s", out.String())
	}
}

// A reused run says so on stdout, not only in the progress on stderr.
func TestVerifySaysWhenItReusesARun(t *testing.T) {
	r := regressionRepo(t)
	storeDir := filepath.Join(t.TempDir(), "s")
	args := []string{"verify", "--no-mutation", "--repo", r.Dir, "--store", storeDir}
	var out, errb bytes.Buffer
	run(args, &out, &errb)
	if strings.Contains(out.String(), "reused") {
		t.Fatalf("first run claims reuse:\n%s", out.String())
	}
	out.Reset()
	run(args, &out, &errb)
	lines := strings.SplitN(out.String(), "\n", 3)
	if len(lines) < 2 || !strings.HasPrefix(lines[1], "reused run_") {
		t.Fatalf("second run's report does not say it was reused:\n%s", out.String())
	}
	out.Reset()
	run(append(args, "--json"), &out, &errb)
	if !strings.Contains(out.String(), `"reused": true`) {
		t.Fatalf("JSON lacks reused:\n%s", out.String())
	}
}
