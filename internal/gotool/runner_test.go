package gotool

import (
	"context"
	"regexp"
	"testing"

	"github.com/ravistakumar/trysquare/internal/testrepo"
)

func TestRunnerTestPassAndFail(t *testing.T) {
	r := testrepo.New(t)
	r.GoModule(t, "example.com/m")
	r.Write(t, "a_test.go", `package m

import "testing"

func TestOK(t *testing.T) {}
func TestBad(t *testing.T) { t.Fatal("bad") }
`)
	evs, res, _, err := Runner{Dir: r.Dir}.Test(context.Background(), []string{"-count=1", "./..."})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 1 {
		t.Fatalf("got exit %d, want 1", res.ExitCode)
	}
	p := Collect(evs)["example.com/m"]
	if p == nil {
		t.Fatalf("no result for example.com/m")
	}
	if p.Tests["TestOK"].Outcome != Pass || p.Tests["TestBad"].Outcome != Fail {
		t.Fatalf("got TestOK %q TestBad %q, want pass and fail", p.Tests["TestOK"].Outcome, p.Tests["TestBad"].Outcome)
	}
}

func TestRunnerVersion(t *testing.T) {
	v, err := Runner{Dir: t.TempDir()}.Version(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^go1\.\d+`).MatchString(v) {
		t.Fatalf("got version %q, want go1.N", v)
	}
}

func TestRunnerOutputError(t *testing.T) {
	_, err := Runner{Dir: t.TempDir()}.Output(context.Background(), "list", "-json", "./...")
	if err == nil {
		t.Fatal("go list outside a module succeeded, want an error carrying stderr")
	}
}
