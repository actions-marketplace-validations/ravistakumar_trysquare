package golang

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func suiteRepo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/s")
	r.Write(t, "ok/ok_test.go", "package ok\n\nimport \"testing\"\n\nfunc TestPass(t *testing.T) {}\nfunc TestFail(t *testing.T) { t.Fatal(\"no\") }\nfunc TestSkip(t *testing.T) { t.Skip(\"later\") }\n")
	r.Write(t, "broken/b.go", "package broken\n\nfunc F() int { return \"x\" }\n")
	r.Write(t, "broken/b_test.go", "package broken\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { F() }\n")
	r.Write(t, "slow/s_test.go", "package slow\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestSlow(t *testing.T) { time.Sleep(20 * time.Second) }\n")
	r.Write(t, "flaky/f_test.go", `package flaky

import (
	"os"
	"testing"
)

func TestFlaky(t *testing.T) {
	if _, err := os.Stat("marker"); err != nil {
		os.WriteFile("marker", nil, 0o644)
		t.Fatal("first run fails")
	}
}
`)
	r.Write(t, "panics/p_test.go", "package panics\n\nimport \"testing\"\n\nfunc TestBoom(t *testing.T) { panic(\"boom\") }\n")
	return r
}

func TestRunSuite(t *testing.T) {
	r := suiteRepo(t)
	ws := loadWS(t, r.Dir)
	paths := []string{"example.com/s/ok", "example.com/s/broken", "example.com/s/slow", "example.com/s/flaky", "example.com/s/panics", "example.com/s/gone"}
	run, err := RunSuite(context.Background(), ws, paths, SuiteOptions{Timeout: 3 * time.Second, Rerun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(run.GoVersion, "go1.") {
		t.Fatalf("got go version %q", run.GoVersion)
	}
	want := map[string]evidence.PackageStatus{
		"example.com/s/ok":     evidence.PackageFail,
		"example.com/s/broken": evidence.PackageBuildFailed,
		"example.com/s/slow":   evidence.PackageTimeout,
		"example.com/s/flaky":  evidence.PackagePass,
		"example.com/s/panics": evidence.PackageFail,
		"example.com/s/gone":   evidence.PackageMissing,
	}
	for p, st := range want {
		pr := run.Package(p)
		if pr == nil {
			t.Fatalf("no result for %s", p)
		}
		if pr.Status != st {
			t.Errorf("%s: got status %q, want %q", p, pr.Status, st)
		}
	}
	ok := run.Package("example.com/s/ok").Tests
	if ok["TestPass"] != evidence.TestPass || ok["TestFail"] != evidence.TestFail || ok["TestSkip"] != evidence.TestSkip {
		t.Fatalf("got ok tests %v", ok)
	}
	if got := run.Package("example.com/s/flaky").Tests["TestFlaky"]; got != evidence.TestFlaky {
		t.Fatalf("got TestFlaky %q, want flaky", got)
	}
	if got := run.Package("example.com/s/panics").Tests["TestBoom"]; got != evidence.TestFail {
		t.Fatalf("got TestBoom %q, want fail", got)
	}
	if got := run.Package("example.com/s/slow").Tests["TestSlow"]; got != evidence.TestInterrupted {
		t.Fatalf("got TestSlow %q, want interrupted", got)
	}
	if !strings.Contains(run.Package("example.com/s/ok").Output, "no") {
		t.Fatalf("failure output not kept: %q", run.Package("example.com/s/ok").Output)
	}
}
