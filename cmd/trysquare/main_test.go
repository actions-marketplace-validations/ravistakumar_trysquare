package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersionCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"version"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if !strings.HasPrefix(out.String(), "trysquare dev") {
		t.Fatalf("got %q, want it to start with %q", out.String(), "trysquare dev")
	}
}

func TestUnknownCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"frobnicate"}, &out, &errb); code != 2 {
		t.Fatalf("got exit %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "usage:") {
		t.Fatalf("stderr %q has no usage text", errb.String())
	}
}

func TestVerifyTimeoutHelp(t *testing.T) {
	var out, errb bytes.Buffer
	run([]string{"verify", "-h"}, &out, &errb)
	lines := strings.Split(errb.String(), "\n")
	help := ""
	for i, l := range lines {
		if strings.Contains(l, "-timeout") && i+1 < len(lines) {
			help = l + "\n" + lines[i+1]
		}
	}
	// The limit covers mutation testing only, counted from the start of
	// the run; tests on base and head are never cut short.
	if !strings.Contains(help, "mutation") || strings.Contains(help, "stop the run") {
		t.Fatalf("-timeout help does not say it limits mutation testing:\n%s", errb.String())
	}
}

func TestVersionFlag(t *testing.T) {
	for _, arg := range []string{"--version", "-v"} {
		var out, errb bytes.Buffer
		if code := run([]string{arg}, &out, &errb); code != 0 || !strings.HasPrefix(out.String(), "trysquare dev") {
			t.Errorf("%s: exit %d, stdout %q", arg, code, out.String())
		}
	}
}
