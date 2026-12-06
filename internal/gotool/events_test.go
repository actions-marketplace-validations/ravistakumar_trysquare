package gotool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rec = "example.com/rec/"

func collectFile(t *testing.T, name string) map[string]*PackageResult {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var evs []Event
	if err := ParseEvents(f, func(e Event) { evs = append(evs, e) }); err != nil {
		t.Fatalf("ParseEvents(%s): %v", name, err)
	}
	return Collect(evs)
}

func pkg(t *testing.T, res map[string]*PackageResult, path string) *PackageResult {
	t.Helper()
	p := res[path]
	if p == nil {
		keys := make([]string, 0, len(res))
		for k := range res {
			keys = append(keys, k)
		}
		t.Fatalf("no result for package %q; have %v", path, keys)
	}
	return p
}

func wantTest(t *testing.T, p *PackageResult, name string, want Outcome) {
	t.Helper()
	tr := p.Tests[name]
	if tr == nil {
		t.Fatalf("package %s has no top-level test %s", p.ImportPath, name)
	}
	if tr.Outcome != want {
		t.Fatalf("test %s: got outcome %q, want %q", name, tr.Outcome, want)
	}
}

func TestCollectPass(t *testing.T) {
	p := pkg(t, collectFile(t, "pass.jsonl"), rec+"pass")
	wantTest(t, p, "TestA", Pass)
	wantTest(t, p, "TestB", Pass)
	if p.Outcome != Pass || !p.Ran || p.BuildFailed {
		t.Fatalf("got outcome %q ran %v buildFailed %v, want pass, true, false", p.Outcome, p.Ran, p.BuildFailed)
	}
}

func TestCollectFail(t *testing.T) {
	p := pkg(t, collectFile(t, "fail.jsonl"), rec+"fail")
	wantTest(t, p, "TestA", Fail)
	wantTest(t, p, "TestOK", Pass)
	if p.Outcome != Fail {
		t.Fatalf("got package outcome %q, want fail", p.Outcome)
	}
	if !strings.Contains(p.Tests["TestA"].Output, "boom") {
		t.Fatalf("TestA output %q does not contain the failure message", p.Tests["TestA"].Output)
	}
}

func TestCollectSkip(t *testing.T) {
	p := pkg(t, collectFile(t, "skip.jsonl"), rec+"skip")
	wantTest(t, p, "TestS", Skip)
}

func TestCollectSubtests(t *testing.T) {
	p := pkg(t, collectFile(t, "subtests.jsonl"), rec+"subtests")
	wantTest(t, p, "TestT", Fail)
	if len(p.Tests) != 1 {
		t.Fatalf("got %d top-level tests, want 1 (subtests must not be listed)", len(p.Tests))
	}
	if p.Subtests != 2 {
		t.Fatalf("got %d subtests, want 2", p.Subtests)
	}
}

func TestCollectPauseCont(t *testing.T) {
	p := pkg(t, collectFile(t, "pausecont.jsonl"), rec+"pausecont")
	wantTest(t, p, "TestP1", Pass)
	wantTest(t, p, "TestP2", Pass)
}

func TestCollectBuildFail(t *testing.T) {
	for _, name := range []string{"build_fail.jsonl", "build_fail_legacy.txt"} {
		t.Run(name, func(t *testing.T) {
			p := pkg(t, collectFile(t, name), rec+"buildfail")
			if !p.BuildFailed || p.Ran {
				t.Fatalf("got buildFailed %v ran %v, want true, false", p.BuildFailed, p.Ran)
			}
		})
	}
	p := pkg(t, collectFile(t, "build_fail.jsonl"), rec+"buildfail")
	if !strings.Contains(p.BuildOutput, "cannot use") {
		t.Fatalf("build output %q does not hold the compiler message", p.BuildOutput)
	}
}

func TestCollectBuildFailPlainText(t *testing.T) {
	p := pkg(t, collectFile(t, "build_fail_text.txt"), rec+"old")
	if !p.BuildFailed || !strings.Contains(p.BuildOutput, "syntax error") {
		t.Fatalf("got buildFailed %v output %q, want true and the compiler message", p.BuildFailed, p.BuildOutput)
	}
}

func TestCollectTimeout(t *testing.T) {
	p := pkg(t, collectFile(t, "timeout.jsonl"), rec+"timeout")
	if !p.TimedOut {
		t.Fatal("TimedOut is false, want true")
	}
	wantTest(t, p, "TestSlow", Interrupted)
	if p.Panicked {
		t.Fatal("a timeout must not count as a panic")
	}
}

func TestCollectPanic(t *testing.T) {
	p := pkg(t, collectFile(t, "panics.jsonl"), rec+"panics")
	wantTest(t, p, "TestPanic", Fail)
	if !p.Panicked || p.TimedOut {
		t.Fatalf("got panicked %v timedOut %v, want true, false", p.Panicked, p.TimedOut)
	}
}

func TestCollectUnknownAction(t *testing.T) {
	p := pkg(t, collectFile(t, "unknown_action.jsonl"), rec+"u")
	wantTest(t, p, "TestA", Pass)
	if p.Outcome != Pass {
		t.Fatalf("got package outcome %q, want pass", p.Outcome)
	}
}

func TestCollectNoTests(t *testing.T) {
	p := pkg(t, collectFile(t, "no_tests.jsonl"), rec+"notests")
	if !p.NoTests || p.Ran {
		t.Fatalf("got noTests %v ran %v, want true, false", p.NoTests, p.Ran)
	}
}

func TestParseEventsKeepsNonJSONLines(t *testing.T) {
	var evs []Event
	err := ParseEvents(strings.NewReader("go: invalid overlay\n{\"Action\":\"start\",\"Package\":\"p\"}\n"), func(e Event) { evs = append(evs, e) })
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[0].Action != "text" || evs[0].Output != "go: invalid overlay" {
		t.Fatalf("got %+v, want a text event then a start event", evs)
	}
}

func TestCollectMarkersInTestOutputAreIgnored(t *testing.T) {
	stream := `{"Action":"start","Package":"x/p"}
{"Action":"run","Package":"x/p","Test":"TestNoisy"}
{"Action":"output","Package":"x/p","Test":"TestNoisy","Output":"FAIL\tx/q [build failed]\n"}
{"Action":"output","Package":"x/p","Test":"TestNoisy","Output":"?   \tx/r\t[no test files]\n"}
{"Action":"pass","Package":"x/p","Test":"TestNoisy","Elapsed":0}
{"Action":"output","Package":"x/p","Output":"ok  \tx/p\t0.01s\n"}
{"Action":"pass","Package":"x/p","Elapsed":0.01}
`
	var evs []Event
	if err := ParseEvents(strings.NewReader(stream), func(e Event) { evs = append(evs, e) }); err != nil {
		t.Fatal(err)
	}
	p := pkg(t, Collect(evs), "x/p")
	if p.BuildFailed || p.NoTests {
		t.Fatalf("a test's own output set buildFailed=%v noTests=%v", p.BuildFailed, p.NoTests)
	}
	wantTest(t, p, "TestNoisy", Pass)
}
