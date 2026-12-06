package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func TestAssessJSON(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "internal/auth/token.go", "package auth\n")
	r.Commit(t, "base")
	r.Write(t, "internal/auth/token.go", "package auth\n\nvar X = 1\n")
	var out, errb bytes.Buffer
	if code := run([]string{"assess", "--repo", r.Dir, "--json"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	var got struct{ Level string }
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	if got.Level != "high" {
		t.Fatalf("got level %q, want high", got.Level)
	}
}

func TestAssessText(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "go.mod", "module x\n")
	var out, errb bytes.Buffer
	if code := run([]string{"assess", "--repo", r.Dir}, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "risk: medium") || !strings.Contains(out.String(), "go.mod") {
		t.Fatalf("text output %q lacks the level or the file", out.String())
	}
}

func TestAssessNotRepo(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"assess", "--repo", t.TempDir()}, &out, &errb); code != 2 {
		t.Fatalf("got exit %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "not inside a git work tree") {
		t.Fatalf("stderr %q does not explain the error", errb.String())
	}
}

func TestAssessTextEscapesControlCharacters(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "evil\x1b[2J.md", "x\n")
	var out, errb bytes.Buffer
	if code := run([]string{"assess", "--repo", r.Dir}, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if strings.ContainsRune(out.String(), '\x1b') {
		t.Fatalf("output contains a raw escape character: %q", out.String())
	}
	if !strings.Contains(out.String(), `evil\x1b[2J.md`) {
		t.Fatalf("output %q does not show the escaped file name", out.String())
	}
}

func TestCleanEscapesInvisibleRunes(t *testing.T) {
	for _, in := range []string{"a‮b", "a⁦b", "a‎b", "a\u0085b", "a\x1bb"} {
		got := clean(in)
		for _, r := range got {
			if r > 0x7e || r < 0x20 {
				t.Errorf("clean(%q) = %q still contains %U", in, got, r)
			}
		}
	}
	if got := clean("naïve/ünï.go"); got != "naïve/ünï.go" {
		t.Errorf("clean changed printable text: %q", got)
	}
}
