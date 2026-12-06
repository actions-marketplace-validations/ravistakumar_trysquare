package verdict

import (
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/config"
	"github.com/ravistakumar/trysquare/internal/evidence"
)

func ref(p, t string) evidence.TestRef { return evidence.TestRef{Package: p, Test: t} }

func emptySuite() *evidence.SuiteDiff {
	return &evidence.SuiteDiff{BaseAvailable: true}
}

// clean is a complete, mutated run with nothing wrong.
func clean() *evidence.Evidence {
	return &evidence.Evidence{
		Base:     evidence.Base{Kind: evidence.BaseLocalDefault, SHA: "abc"},
		Risk:     evidence.Risk{Level: evidence.LevelLow},
		Suite:    emptySuite(),
		Mutation: &evidence.Mutation{Complete: true, Counts: map[evidence.MutantStatus]int{evidence.Killed: 3}},
	}
}

func survivors(e *evidence.Evidence, n int) {
	e.Mutation.Counts[evidence.Survived] = n
}

func uncovered(e *evidence.Evidence, n int) {
	e.Coverage = []evidence.FileCoverage{{Path: "a.go", ChangedLines: 10, CoveredLines: 10 - n, Measured: true}}
}

func TestDecide(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(e *evidence.Evidence)
		policy   Policy
		code     string // reason expected ("" means none)
		severity evidence.Severity
		result   string
		message  string // substring of the reason's message
	}{
		{name: "clean run passes", mutate: func(*evidence.Evidence) {}, result: evidence.ResultPass},
		{name: "newly failing", mutate: func(e *evidence.Evidence) {
			e.Suite.NewlyFailing = []evidence.TestRef{ref("p", "TestA"), ref("p", "TestB")}
		},
			code: "tests_newly_failing", severity: evidence.SeverityFail, result: evidence.ResultFail, message: "2 tests newly failing"},
		{name: "build broken", mutate: func(e *evidence.Evidence) { e.Suite.BuildBroken = []string{"p"} },
			code: "build_broken", severity: evidence.SeverityFail, result: evidence.ResultFail, message: "1 package"},
		{name: "broken on both sides", mutate: func(e *evidence.Evidence) { e.Suite.BrokenBoth = []string{"p"} },
			code: "build_broken_both", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "1 package builds on neither side"},
		{name: "changed files not testable", mutate: func(e *evidence.Evidence) {
			e.Coverage = []evidence.FileCoverage{{Path: "a.go", ChangedLines: 3, Reason: "the package does not build"}}
		},
			code: "not_evaluated", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "the package does not build"},
		{name: "package failures", mutate: func(e *evidence.Evidence) { e.Suite.PackageFailures = []string{"p"} },
			code: "package_failures", severity: evidence.SeverityFail, result: evidence.ResultFail},
		{name: "tests removed", mutate: func(e *evidence.Evidence) { e.Suite.Removed = []evidence.TestRef{ref("p", "TestA")} },
			code: "tests_removed", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "1 test removed"},
		{name: "newly skipped", mutate: func(e *evidence.Evidence) { e.Suite.NewlySkipped = []evidence.TestRef{ref("p", "TestA")} },
			code: "tests_newly_skipped", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "1 test newly skipped"},
		{name: "test edits warn", mutate: func(e *evidence.Evidence) {
			e.TestEdits = []evidence.TestEdit{{Path: "a_test.go", Kind: evidence.EditBodyChanged}}
		},
			code: "test_edits", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "1 pre-existing test edited"},
		{name: "test edits fail by policy", mutate: func(e *evidence.Evidence) {
			e.TestEdits = []evidence.TestEdit{{Path: "a_test.go", Kind: evidence.EditBodyChanged}}
		},
			policy: Policy{FailOnTestEdits: true}, code: "test_edits", severity: evidence.SeverityFail, result: evidence.ResultFail},
		{name: "survivors warn", mutate: func(e *evidence.Evidence) { survivors(e, 2) },
			code: "mutants_survived", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "2 surviving mutants on changed lines"},
		{name: "survivors fail by policy", mutate: func(e *evidence.Evidence) { survivors(e, 1) },
			policy: Policy{FailOnSurvivors: true}, code: "mutants_survived", severity: evidence.SeverityFail, result: evidence.ResultFail, message: "1 surviving mutant on changed lines"},
		{name: "uncovered warn", mutate: func(e *evidence.Evidence) { uncovered(e, 3) },
			code: "lines_uncovered", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "3 changed lines not covered"},
		{name: "uncovered fail by policy", mutate: func(e *evidence.Evidence) { uncovered(e, 1) },
			policy: Policy{FailOnUncovered: true}, code: "lines_uncovered", severity: evidence.SeverityFail, result: evidence.ResultFail},
		{name: "high risk with gaps warns", mutate: func(e *evidence.Evidence) { e.Risk.Level = evidence.LevelHigh; survivors(e, 1) },
			code: "risk_with_gaps", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "high"},
		{name: "high risk without gaps says nothing", mutate: func(e *evidence.Evidence) { e.Risk.Level = evidence.LevelCritical },
			result: evidence.ResultPass},
		{name: "risk at policy level with gaps fails", mutate: func(e *evidence.Evidence) { e.Risk.Level = evidence.LevelMedium; uncovered(e, 1) },
			policy: Policy{FailOnRisk: evidence.LevelMedium}, code: "risk_with_gaps", severity: evidence.SeverityFail, result: evidence.ResultFail},
		{name: "risk below policy level with gaps is not flagged", mutate: func(e *evidence.Evidence) { e.Risk.Level = evidence.LevelMedium; uncovered(e, 1) },
			policy: Policy{FailOnRisk: evidence.LevelHigh}, code: "", result: evidence.ResultWarn},
		{name: "config changed", mutate: func(e *evidence.Evidence) {
			e.Changes.Files = []evidence.FileChange{{Path: "trysquare.yaml", Status: evidence.StatusModified}}
		}, code: "config_changed", severity: evidence.SeverityWarn, result: evidence.ResultWarn},
		{name: "nested trysquare.yaml is not the config", mutate: func(e *evidence.Evidence) {
			e.Changes.Files = []evidence.FileChange{{Path: "sub/trysquare.yaml", Status: evidence.StatusAdded}}
		}, result: evidence.ResultPass},
		{name: "suppressions added", mutate: func(e *evidence.Evidence) {
			e.Mutation.Suppressions = []evidence.Suppression{{Path: "a.go", Line: 3, AddedInChange: true}, {Path: "a.go", Line: 9}}
		}, code: "suppressions_added", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "1 trysquare:ignore"},
		{name: "tool errors", mutate: func(e *evidence.Evidence) { e.Mutation.Counts[evidence.ToolError] = 2 },
			code: "tool_errors", severity: evidence.SeverityWarn, result: evidence.ResultWarn, message: "2"},
		{name: "flaky is info", mutate: func(e *evidence.Evidence) { e.Suite.Flaky = []evidence.TestRef{ref("p", "TestA")} },
			code: "flaky_tests", severity: evidence.SeverityInfo, result: evidence.ResultPass},
		{name: "no base is info", mutate: func(e *evidence.Evidence) { e.Base = evidence.Base{Kind: evidence.BaseEmpty, SHA: "4b825dc"} },
			code: "no_base", severity: evidence.SeverityInfo, result: evidence.ResultPass},
		{name: "mutation skipped is info", mutate: func(e *evidence.Evidence) { e.Mutation = nil },
			code: "mutation_skipped", severity: evidence.SeverityInfo, result: evidence.ResultPass},
		{name: "incomplete mutation is info", mutate: func(e *evidence.Evidence) { e.Mutation.Complete = false },
			code: "incomplete", severity: evidence.SeverityInfo, result: evidence.ResultPass},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := clean()
			tc.mutate(e)
			v := Decide(e, tc.policy)
			if v.Result != tc.result {
				t.Errorf("result %q, want %q (reasons %+v)", v.Result, tc.result, v.Reasons)
			}
			if tc.code == "" {
				for _, r := range v.Reasons {
					if r.Severity != evidence.SeverityInfo && tc.result == evidence.ResultPass {
						t.Errorf("unexpected reason %+v", r)
					}
					if r.Code == "risk_with_gaps" && tc.name == "risk below policy level with gaps is not flagged" {
						t.Errorf("unexpected reason %+v", r)
					}
				}
				return
			}
			var got *evidence.Reason
			for i := range v.Reasons {
				if v.Reasons[i].Code == tc.code {
					got = &v.Reasons[i]
				}
			}
			if got == nil {
				t.Fatalf("no %s reason in %+v", tc.code, v.Reasons)
			}
			if got.Severity != tc.severity {
				t.Errorf("%s severity %q, want %q", tc.code, got.Severity, tc.severity)
			}
			if !strings.Contains(got.Message, tc.message) {
				t.Errorf("%s message %q does not contain %q", tc.code, got.Message, tc.message)
			}
		})
	}
}

func TestDecideStatus(t *testing.T) {
	e := clean()
	if v := Decide(e, Policy{}); v.Status != evidence.StatusComplete {
		t.Errorf("status %q, want complete", v.Status)
	}
	e.Mutation.Complete = false
	if v := Decide(e, Policy{}); v.Status != evidence.StatusIncomplete {
		t.Errorf("status %q, want incomplete", v.Status)
	}
	e = clean()
	e.Verdict.Status = evidence.StatusStale
	if v := Decide(e, Policy{}); v.Status != evidence.StatusStale {
		t.Errorf("status %q, want stale kept", v.Status)
	}
	e = clean()
	e.Verdict.Status = evidence.StatusIncomplete
	if v := Decide(e, Policy{}); v.Status != evidence.StatusIncomplete {
		t.Errorf("status %q, want incomplete kept", v.Status)
	}
}

func TestDecideKeepsOtherReasons(t *testing.T) {
	e := clean()
	e.Verdict.Reasons = []evidence.Reason{{Code: "timed_out", Severity: evidence.SeverityWarn, Message: "The run hit its time limit."}}
	v := Decide(e, Policy{})
	if v.Result != evidence.ResultWarn || len(v.Reasons) == 0 || v.Reasons[0].Code != "timed_out" {
		t.Fatalf("pipeline reason not kept: %+v", v)
	}
	// Deciding twice does not duplicate computed reasons.
	e.Suite.Flaky = []evidence.TestRef{ref("p", "TestA")}
	e.Verdict = Decide(e, Policy{})
	v = Decide(e, Policy{})
	n := 0
	for _, r := range v.Reasons {
		if r.Code == "flaky_tests" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("flaky_tests appears %d times", n)
	}
}

func TestPolicyFrom(t *testing.T) {
	c := config.Default()
	c.FailOn.Survivors = true
	c.FailOn.TestEdits = true
	c.FailOn.UncoveredLines = true
	c.FailOn.Risk = "High"
	p := PolicyFrom(c)
	want := Policy{FailOnSurvivors: true, FailOnTestEdits: true, FailOnUncovered: true, FailOnRisk: evidence.LevelHigh}
	if p != want {
		t.Fatalf("PolicyFrom = %+v, want %+v", p, want)
	}
	if p := PolicyFrom(config.Default()); p != (Policy{}) {
		t.Fatalf("default policy %+v, want zero", p)
	}
}

func TestDecideNewTestsWithoutAssertions(t *testing.T) {
	e := clean()
	e.Unasserted = []evidence.TestAt{{Path: "a_test.go", Test: "TestA", Line: 3}, {Path: "a_test.go", Test: "TestB", Line: 9}}
	v := Decide(e, Policy{})
	if v.Result != evidence.ResultWarn || len(v.Reasons) != 1 {
		t.Fatalf("verdict %+v, want one warning", v)
	}
	r := v.Reasons[0]
	if r.Code != "tests_without_assertions" || r.Message != "2 new tests assert nothing." {
		t.Fatalf("reason %+v", r)
	}
}
