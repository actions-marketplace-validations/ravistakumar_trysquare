// Package verdict turns the evidence of a run into pass, warn or fail.
package verdict

import (
	"fmt"
	"strings"

	"github.com/ravistakumar/trysquare/internal/config"
	"github.com/ravistakumar/trysquare/internal/evidence"
)

// Policy is what a team has chosen to fail on, beyond the defaults.
type Policy struct {
	FailOnSurvivors, FailOnTestEdits, FailOnUncovered bool
	FailOnRisk                                        evidence.Level // "" means never
}

// PolicyFrom reads the policy from a validated config.
func PolicyFrom(c config.Config) Policy {
	p := Policy{
		FailOnSurvivors: c.FailOn.Survivors,
		FailOnTestEdits: c.FailOn.TestEdits,
		FailOnUncovered: c.FailOn.UncoveredLines,
	}
	if c.FailOn.Risk != "" {
		p.FailOnRisk, _ = evidence.ParseLevel(c.FailOn.Risk)
	}
	return p
}

// computed lists the reason codes Decide derives from the evidence. Any
// other reason already on the verdict (from the pipeline) is kept.
var computed = map[string]bool{
	"tests_newly_failing": true, "build_broken": true, "package_failures": true,
	"tests_removed": true, "tests_newly_skipped": true, "test_edits": true,
	"mutants_survived": true, "lines_uncovered": true, "risk_with_gaps": true,
	"config_changed": true, "suppressions_added": true, "tool_errors": true,
	"flaky_tests": true, "no_base": true, "mutation_skipped": true, "incomplete": true,
	"build_broken_both": true, "not_evaluated": true, "tests_without_assertions": true,
}

// ConfigPath is the config file, at the repository root.
const ConfigPath = "trysquare.yaml"

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func sev(fail bool) evidence.Severity {
	if fail {
		return evidence.SeverityFail
	}
	return evidence.SeverityWarn
}

// Uncovered counts the changed lines no test executed, over measured files.
func Uncovered(e *evidence.Evidence) int {
	n := 0
	for _, c := range e.Coverage {
		if c.Measured {
			n += c.ChangedLines - c.CoveredLines
		}
	}
	return n
}

// notEvaluated counts changed files whose coverage could not be measured
// because their package was unusable (it does not build, or its tests fail
// or hang without any mutant), and joins the distinct reasons.
func notEvaluated(e *evidence.Evidence) (int, string) {
	n := 0
	var why []string
	seen := map[string]bool{}
	for _, c := range e.Coverage {
		if c.Measured || c.Reason == "" {
			continue
		}
		n++
		if !seen[c.Reason] {
			seen[c.Reason] = true
			why = append(why, c.Reason)
		}
	}
	return n, strings.Join(why, "; ")
}

func itsTheir(n int) string {
	if n == 1 {
		return "its"
	}
	return "their"
}

// Decide computes the verdict. A status already set to stale or incomplete
// is kept; reasons the pipeline added are kept ahead of computed ones.
func Decide(e *evidence.Evidence, p Policy) evidence.Verdict {
	var reasons []evidence.Reason
	for _, r := range e.Verdict.Reasons {
		if !computed[r.Code] {
			reasons = append(reasons, r)
		}
	}
	add := func(code string, s evidence.Severity, msg string) {
		reasons = append(reasons, evidence.Reason{Code: code, Severity: s, Message: msg})
	}

	if s := e.Suite; s != nil {
		if n := len(s.NewlyFailing); n > 0 {
			add("tests_newly_failing", evidence.SeverityFail, plural(n, "test newly failing.", "tests newly failing."))
		}
		if n := len(s.BuildBroken); n > 0 {
			add("build_broken", evidence.SeverityFail, "The build broke in "+plural(n, "package.", "packages."))
		}
		if n := len(s.BrokenBoth); n > 0 {
			add("build_broken_both", evidence.SeverityWarn, plural(n, "package builds", "packages build")+" on neither side, so "+itsTheir(n)+" tests did not run: "+strings.Join(s.BrokenBoth, ", ")+".")
		}
		if n := len(s.PackageFailures); n > 0 {
			add("package_failures", evidence.SeverityFail, plural(n, "package failed", "packages failed")+" without any failing test (a panic, a timeout or TestMain).")
		}
		if n := len(s.Removed); n > 0 {
			add("tests_removed", evidence.SeverityWarn, plural(n, "test removed.", "tests removed."))
		}
		if n := len(s.NewlySkipped); n > 0 {
			add("tests_newly_skipped", evidence.SeverityWarn, plural(n, "test newly skipped.", "tests newly skipped."))
		}
	}
	if n := len(e.TestEdits); n > 0 {
		add("test_edits", sev(p.FailOnTestEdits), plural(n, "pre-existing test edited.", "pre-existing tests edited."))
	}
	if n := len(e.Unasserted); n > 0 {
		add("tests_without_assertions", evidence.SeverityWarn, plural(n, "new test asserts", "new tests assert")+" nothing.")
	}
	survived := 0
	if e.Mutation != nil {
		survived = e.Mutation.Counts[evidence.Survived]
	}
	if survived > 0 {
		add("mutants_survived", sev(p.FailOnSurvivors), plural(survived, "surviving mutant", "surviving mutants")+" on changed lines.")
	}
	if files, why := notEvaluated(e); files > 0 {
		add("not_evaluated", evidence.SeverityWarn, plural(files, "changed file", "changed files")+" could not be tested: "+why+".")
	}
	unc := Uncovered(e)
	if unc > 0 {
		add("lines_uncovered", sev(p.FailOnUncovered), plural(unc, "changed line", "changed lines")+" not covered by any test.")
	}
	if survived > 0 || unc > 0 {
		lvl := e.Risk.Level
		atPolicy := p.FailOnRisk != "" && lvl.Rank() >= p.FailOnRisk.Rank()
		if atPolicy || lvl.Rank() >= evidence.LevelHigh.Rank() {
			add("risk_with_gaps", sev(atPolicy), fmt.Sprintf("The change is %s risk and has gaps in its tests.", lvl))
		}
	}
	for _, f := range e.Changes.Files {
		if f.Path == ConfigPath || f.OldPath == ConfigPath {
			add("config_changed", evidence.SeverityWarn, "The change edits trysquare.yaml; this run used the base commit's config.")
			break
		}
	}
	if e.Mutation != nil {
		added := 0
		for _, s := range e.Mutation.Suppressions {
			if s.AddedInChange {
				added++
			}
		}
		if added > 0 {
			add("suppressions_added", evidence.SeverityWarn, plural(added, "trysquare:ignore comment", "trysquare:ignore comments")+" added in this change.")
		}
		if n := e.Mutation.Counts[evidence.ToolError]; n > 0 {
			add("tool_errors", evidence.SeverityWarn, plural(n, "mutant", "mutants")+" could not be evaluated because of tool errors.")
		}
	}
	if e.Suite != nil {
		if n := len(e.Suite.Flaky); n > 0 {
			add("flaky_tests", evidence.SeverityInfo, plural(n, "flaky test", "flaky tests")+" (failed, then passed when run again).")
		}
	}
	if e.Base.Kind == evidence.BaseEmpty {
		add("no_base", evidence.SeverityInfo, "No base commit: everything counts as new.")
	}
	if e.Suite != nil && e.Mutation == nil {
		add("mutation_skipped", evidence.SeverityInfo, "Mutation testing was not run.")
	}

	status := evidence.StatusComplete
	if e.Mutation != nil && !e.Mutation.Complete {
		status = evidence.StatusIncomplete
	}
	if e.Verdict.Status == evidence.StatusStale || e.Verdict.Status == evidence.StatusIncomplete {
		status = e.Verdict.Status
	}
	if status == evidence.StatusIncomplete {
		add("incomplete", evidence.SeverityInfo, "The run is incomplete: some checks did not finish.")
	}

	result := evidence.ResultPass
	for _, r := range reasons {
		switch r.Severity {
		case evidence.SeverityFail:
			result = evidence.ResultFail
		case evidence.SeverityWarn:
			if result == evidence.ResultPass {
				result = evidence.ResultWarn
			}
		}
	}
	if reasons == nil {
		reasons = []evidence.Reason{}
	}
	return evidence.Verdict{Result: result, Status: status, Reasons: reasons}
}
