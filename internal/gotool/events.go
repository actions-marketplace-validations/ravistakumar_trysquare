// Package gotool drives the Go toolchain and reads what `go test -json`
// reports.
//
// Every verdict trysquare gives rests on telling apart "a test failed",
// "the code did not compile" and "the tool itself went wrong". The parser
// here is deliberately forgiving about the stream (unknown actions, unknown
// fields and stray non-JSON lines are all kept) and deliberately strict about
// what counts as evidence: a package only "ran" if its test binary actually
// produced a result.
package gotool

import (
	"bufio"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"
)

// Event is one line of `go test -json` output. Lines that are not JSON become
// events with Action "text" and the line in Output.
type Event struct {
	Time        time.Time
	Action      string
	Package     string
	ImportPath  string
	Test        string
	Elapsed     float64
	Output      string
	OutputType  string
	FailedBuild string
	Key         string
	Value       string
	Path        string
}

// ParseEvents calls fn for each line of r. It never fails on unknown actions
// or fields; it returns an error only if r cannot be read.
func ParseEvents(r io.Reader, fn func(Event)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "{") {
			var e Event
			if err := json.Unmarshal([]byte(line), &e); err == nil {
				fn(e)
				continue
			}
		}
		fn(Event{Action: "text", Output: line})
	}
	return sc.Err()
}

// Outcome is how a test or package ended.
type Outcome string

const (
	Pass        Outcome = "pass"
	Fail        Outcome = "fail"
	Skip        Outcome = "skip"
	Interrupted Outcome = "interrupted" // started but never finished
)

// TestResult is the result of one top-level test.
type TestResult struct {
	Name    string
	Outcome Outcome
	Elapsed float64
	Output  string // the last 4 KiB of the test's output, subtests included
}

// PackageResult is what one package's test run produced.
type PackageResult struct {
	ImportPath  string
	Ran         bool // the test binary ran and reported a result
	BuildFailed bool
	BuildOutput string  // the last 8 KiB of compiler output
	Outcome     Outcome // the package-level result; "" if there was none
	NoTests     bool
	TimedOut    bool
	Panicked    bool // a panic other than the test timeout
	Elapsed     float64
	Tests       map[string]*TestResult // top-level tests only
	Subtests    int                    // finished subtests, for information
	Output      string                 // the last 8 KiB of package-level output
}

const (
	testOutputMax  = 4 << 10
	buildOutputMax = 8 << 10
)

var buildFailedLine = regexp.MustCompile(`^FAIL\s+(\S+)\s+\[build failed\]`)

// stripVariant turns "example.com/p [example.com/p.test]" into "example.com/p".
func stripVariant(importPath string) string {
	if i := strings.Index(importPath, " ["); i >= 0 {
		return importPath[:i]
	}
	return importPath
}

func tail(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}

func topLevel(test string) (name string, sub bool) {
	if i := strings.IndexByte(test, '/'); i >= 0 {
		return test[:i], true
	}
	return test, false
}

// Collect folds events into one result per package, keyed by import path.
func Collect(events []Event) map[string]*PackageResult {
	res := make(map[string]*PackageResult)
	get := func(path string) *PackageResult {
		p := res[path]
		if p == nil {
			p = &PackageResult{ImportPath: path, Tests: make(map[string]*TestResult)}
			res[path] = p
		}
		return p
	}
	textPkg := "" // the package a run of plain-text compiler output belongs to

	for _, e := range events {
		switch e.Action {
		case "text":
			line := e.Output
			if m := buildFailedLine.FindStringSubmatch(line); m != nil {
				get(m[1]).BuildFailed = true
				textPkg = ""
				continue
			}
			if strings.HasPrefix(line, "# ") {
				textPkg = stripVariant(strings.TrimPrefix(line, "# "))
				continue
			}
			if textPkg != "" {
				p := get(textPkg)
				p.BuildOutput = tail(p.BuildOutput+line+"\n", buildOutputMax)
			}
			continue
		case "build-output":
			p := get(stripVariant(e.ImportPath))
			p.BuildOutput = tail(p.BuildOutput+e.Output, buildOutputMax)
			continue
		case "build-fail":
			get(stripVariant(e.ImportPath)).BuildFailed = true
			continue
		}
		if e.Package == "" {
			continue
		}
		p := get(e.Package)

		if e.Action == "output" {
			out := e.Output
			// go test's own package lines carry these markers; a test that
			// prints them must not change its package's status.
			if e.Test == "" && buildFailedLine.MatchString(out) {
				p.BuildFailed = true
			}
			if e.Test == "" && strings.Contains(out, "[no test files]") {
				p.NoTests = true
			}
			if strings.Contains(out, "panic: test timed out after") {
				p.TimedOut = true
			} else if strings.HasPrefix(out, "panic: ") {
				p.Panicked = true
			}
			if e.Test != "" {
				name, _ := topLevel(e.Test)
				tr := p.Tests[name]
				if tr == nil {
					tr = &TestResult{Name: name, Outcome: Interrupted}
					p.Tests[name] = tr
				}
				tr.Output = tail(tr.Output+out, testOutputMax)
			} else {
				p.Output = tail(p.Output+out, buildOutputMax)
			}
			continue
		}

		if e.Test == "" {
			switch e.Action {
			case "pass", "fail", "skip":
				p.Outcome = Outcome(e.Action)
				p.Elapsed = e.Elapsed
				if e.FailedBuild != "" {
					p.BuildFailed = true
				}
			}
			continue
		}

		name, sub := topLevel(e.Test)
		switch e.Action {
		case "run":
			if !sub && p.Tests[name] == nil {
				p.Tests[name] = &TestResult{Name: name, Outcome: Interrupted}
			}
		case "pass", "fail", "skip":
			if sub {
				p.Subtests++
				continue
			}
			tr := p.Tests[name]
			if tr == nil {
				tr = &TestResult{Name: name}
				p.Tests[name] = tr
			}
			tr.Outcome = Outcome(e.Action)
			tr.Elapsed = e.Elapsed
		}
	}

	for _, p := range res {
		p.Ran = p.Outcome != "" && !p.BuildFailed && !p.NoTests
	}
	return res
}
