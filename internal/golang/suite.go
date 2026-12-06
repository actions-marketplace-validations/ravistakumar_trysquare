package golang

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/gotool"
)

// SuiteOptions control a test suite run.
type SuiteOptions struct {
	Flags   []string      // extra go test flags from the config
	Timeout time.Duration // passed to go test -timeout
	Rerun   bool          // rerun failing tests once to spot flaky ones
}

const outputMax = 4 << 10

// RunSuite runs the tests of the given packages, one go test call per module,
// and reports a status and per-test outcomes for each. A requested package
// that does not exist in ws is reported as missing.
func RunSuite(ctx context.Context, ws *Workspace, importPaths []string, o SuiteOptions) (evidence.SuiteRun, error) {
	run := evidence.SuiteRun{Flags: o.Flags, Packages: []evidence.PackageRun{}}
	if run.Flags == nil {
		run.Flags = []string{}
	}
	if v, err := (gotool.Runner{Dir: ws.Root}).Version(ctx); err == nil {
		run.GoVersion = v
	}

	byModule := make(map[string][]string)
	for _, p := range importPaths {
		pkg := ws.Package(p)
		if pkg == nil {
			run.Packages = append(run.Packages, evidence.PackageRun{ImportPath: p, Status: evidence.PackageMissing, Tests: map[string]evidence.TestOutcome{}})
			continue
		}
		byModule[pkg.ModuleDir] = append(byModule[pkg.ModuleDir], p)
	}
	mods := make([]string, 0, len(byModule))
	for m := range byModule {
		mods = append(mods, m)
	}
	sort.Strings(mods)

	for _, mod := range mods {
		paths := byModule[mod]
		runner := gotool.Runner{Dir: filepath.Join(ws.Root, filepath.FromSlash(mod))}
		args := append(testArgs(o), paths...)
		evs, _, stderr, err := runner.Test(ctx, args)
		if err != nil {
			return run, err
		}
		if ctx.Err() != nil {
			return run, ctx.Err()
		}
		results := gotool.Collect(evs)
		for _, p := range paths {
			pr := toPackageRun(p, results[p], stderr)
			if o.Rerun && pr.Status == evidence.PackageFail {
				if err := rerunFailures(ctx, runner, o, &pr); err != nil {
					return run, err
				}
			}
			run.Packages = append(run.Packages, pr)
		}
	}
	sort.Slice(run.Packages, func(i, j int) bool { return run.Packages[i].ImportPath < run.Packages[j].ImportPath })
	return run, nil
}

func testArgs(o SuiteOptions) []string {
	args := []string{"-count=1"}
	if o.Timeout > 0 {
		args = append(args, "-timeout", o.Timeout.String())
	}
	return append(args, o.Flags...)
}

func toPackageRun(path string, r *gotool.PackageResult, stderr []byte) evidence.PackageRun {
	pr := evidence.PackageRun{ImportPath: path, Tests: map[string]evidence.TestOutcome{}}
	if r == nil {
		// go test produced nothing for the package: a go command error.
		pr.Status = evidence.PackageFail
		pr.Output = tail(string(stderr), outputMax)
		return pr
	}
	for name, t := range r.Tests {
		pr.Tests[name] = evidence.TestOutcome(t.Outcome)
	}
	switch {
	case r.BuildFailed:
		pr.Status = evidence.PackageBuildFailed
		pr.Output = tail(r.BuildOutput+string(stderr), outputMax)
	case r.TimedOut:
		pr.Status = evidence.PackageTimeout
		pr.Output = tail(r.Output, outputMax)
	case r.NoTests:
		pr.Status = evidence.PackageNoTests
	case r.Outcome == gotool.Fail:
		pr.Status = evidence.PackageFail
		pr.Output = failureOutput(r)
	default:
		pr.Status = evidence.PackagePass
	}
	return pr
}

func failureOutput(r *gotool.PackageResult) string {
	var names []string
	for name, t := range r.Tests {
		if t.Outcome == gotool.Fail || t.Outcome == gotool.Interrupted {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		b.WriteString(r.Tests[n].Output)
	}
	b.WriteString(r.Output)
	return tail(b.String(), outputMax)
}

// rerunFailures runs a package's failing tests once more. Tests that pass
// the second time are marked flaky; if nothing else failed, the package
// passes.
func rerunFailures(ctx context.Context, runner gotool.Runner, o SuiteOptions, pr *evidence.PackageRun) error {
	var failed []string
	for name, out := range pr.Tests {
		if out == evidence.TestFail {
			failed = append(failed, name)
		}
	}
	if len(failed) == 0 {
		return nil
	}
	sort.Strings(failed)
	args := append(testArgs(o), "-run", RunPattern(failed), pr.ImportPath)
	evs, _, _, err := runner.Test(ctx, args)
	if err != nil {
		return err
	}
	again := gotool.Collect(evs)[pr.ImportPath]
	if again == nil {
		return nil
	}
	for _, name := range failed {
		if t := again.Tests[name]; t != nil && t.Outcome == gotool.Pass {
			pr.Tests[name] = evidence.TestFlaky
		}
	}
	for _, out := range pr.Tests {
		if out == evidence.TestFail || out == evidence.TestInterrupted {
			return nil
		}
	}
	if !again.Panicked && !again.TimedOut {
		pr.Status = evidence.PackagePass
		pr.Output = ""
	}
	return nil
}

// RunPattern builds a -run (or -skip) pattern matching exactly the given
// top-level test names.
func RunPattern(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = regexp.QuoteMeta(n)
	}
	return fmt.Sprintf("^(%s)$", strings.Join(quoted, "|"))
}

func tail(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}
