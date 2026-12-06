package report

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

// Survivor is a surviving mutant, ready to act on.
type Survivor struct {
	ID       string `json:"id"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Change   string `json:"change"`
	TestsRun string `json:"tests_run"`
	Hint     string `json:"hint,omitempty"`
}

// Summary is a bounded view of a run for agents.
type Summary struct {
	RunID         string                        `json:"run_id"`
	Status        string                        `json:"status"`
	Verdict       string                        `json:"verdict"`
	Reasons       []string                      `json:"reasons"`
	Risk          evidence.Level                `json:"risk"`
	Mutants       map[evidence.MutantStatus]int `json:"mutants"`
	Survivors     []Survivor                    `json:"survivors"`
	MoreSurvivors int                           `json:"more_survivors,omitempty"`
	TestChanges   []string                      `json:"test_changes"`
	Uncovered     []string                      `json:"uncovered"` // "path:start-end"
	Trend         *evidence.SurvivorTrend       `json:"trend,omitempty"`
	Next          string                        `json:"next"`
	// Reused is set when the run was not run again because a stored run
	// has the same tree, base commit, config and options.
	Reused     bool   `json:"reused,omitempty"`
	ReportPath string `json:"report_path,omitempty"`
}

const (
	nextStrengthen = "Strengthen tests to kill the survivors, then call verify again. Editing or removing existing tests is detected and reported."
	nextFix        = "Fix the newly failing tests, then call verify again."
	nextNothing    = "Nothing to fix. Use get_evidence for the PR description."
	nextReview     = "Review the reasons above, then call verify again after any change."
	maxListed      = 20
)

// Survivors returns the surviving mutants ordered by path, then line.
func Survivors(e *evidence.Evidence) []evidence.Mutant {
	if e.Mutation == nil {
		return nil
	}
	var out []evidence.Mutant
	for _, m := range e.Mutation.Mutants {
		if m.Status == evidence.Survived {
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Col < out[j].Col
	})
	return out
}

// lineChange returns the mutated source line before and after the mutant,
// trimmed. ok is false when the mutant spans lines or does not match its
// snippet; then only the original and replacement are known.
func lineChange(m evidence.Mutant) (before, after string, ok bool) {
	s := m.Snippet
	if m.Line != m.EndLine || m.Col < 1 || m.EndCol-1 > len(s) || m.EndCol-1 < m.Col-1 || s[m.Col-1:m.EndCol-1] != m.Original {
		return m.Original, m.Replacement, false
	}
	after = s[:m.Col-1] + m.Replacement + s[m.EndCol-1:]
	return shorten(strings.TrimSpace(s), 160), shorten(strings.TrimSpace(after), 160), true
}

func testsRun(m evidence.Mutant) string {
	return fmt.Sprintf("%s in package %s", plural(m.TestsRun, "test", "tests"), path.Base(m.Package))
}

// TestChanges describes the test-suite differences and test edits, most
// serious first.
func TestChanges(e *evidence.Evidence) []string {
	var out []string
	refs := func(label string, rs []evidence.TestRef) {
		for _, r := range rs {
			out = append(out, fmt.Sprintf("%s: %s %s", label, r.Package, r.Test))
		}
	}
	if s := e.Suite; s != nil {
		refs("newly failing", s.NewlyFailing)
		for _, p := range s.BuildBroken {
			out = append(out, "build broken: "+p)
		}
		for _, p := range s.PackageFailures {
			out = append(out, "package failed without a failing test: "+p)
		}
		refs("removed", s.Removed)
		refs("newly skipped", s.NewlySkipped)
	}
	for _, ed := range e.TestEdits {
		out = append(out, "edited: "+editText(ed))
	}
	for _, u := range e.Unasserted {
		out = append(out, fmt.Sprintf("asserts nothing: %s:%d %s", u.Path, u.Line, u.Test))
	}
	if s := e.Suite; s != nil {
		refs("still failing", s.StillFailing)
		refs("flaky", s.Flaky)
		refs("fixed", s.Fixed)
		refs("added", s.Added)
	}
	return out
}

func editText(ed evidence.TestEdit) string {
	where := ed.Path
	if ed.Test != "" {
		where += " " + ed.Test
	}
	switch ed.Kind {
	case evidence.EditAssertionsReduced:
		return fmt.Sprintf("%s (assertions %d → %d)", where, ed.AssertionsBefore, ed.AssertionsAfter)
	case evidence.EditRemoved:
		return where + " (removed)"
	case evidence.EditSkipAdded:
		return where + " (now skips)"
	case evidence.EditTestdataChanged:
		return where + " (test data changed)"
	default:
		return where + " (body changed)"
	}
}

// UncoveredRanges lists changed lines no test executed, as "path:start-end".
func UncoveredRanges(e *evidence.Evidence) []string {
	var out []string
	for _, c := range e.Coverage {
		for _, r := range c.Uncovered {
			if r.Start == r.End {
				out = append(out, fmt.Sprintf("%s:%d", c.Path, r.Start))
			} else {
				out = append(out, fmt.Sprintf("%s:%d-%d", c.Path, r.Start, r.End))
			}
		}
	}
	return out
}

func bound(l []string, n int) []string {
	if len(l) <= n {
		return l
	}
	return append(l[:n:n], fmt.Sprintf("… and %d more", len(l)-n))
}

// Summarize gives agents a bounded view of the run: at most maxSurvivors
// survivors (ordered by path, then line) and short lists.
func Summarize(e *evidence.Evidence, maxSurvivors int) Summary {
	s := Summary{
		RunID: e.RunID, Status: e.Verdict.Status, Verdict: e.Verdict.Result,
		Reasons: []string{}, Risk: e.Risk.Level, Mutants: map[evidence.MutantStatus]int{},
		Survivors: []Survivor{}, TestChanges: []string{}, Uncovered: []string{},
	}
	for _, r := range e.Verdict.Reasons {
		s.Reasons = append(s.Reasons, r.Message)
	}
	if e.Mutation != nil {
		for k, v := range e.Mutation.Counts {
			s.Mutants[k] = v
		}
	}
	all := Survivors(e)
	for i, m := range all {
		if i == maxSurvivors {
			s.MoreSurvivors = len(all) - maxSurvivors
			break
		}
		before, after, _ := lineChange(m)
		s.Survivors = append(s.Survivors, Survivor{
			ID: m.ID, File: Clean(m.Path), Line: m.Line,
			Change: Clean(before + " -> " + after), TestsRun: testsRun(m), Hint: m.Hint,
		})
	}
	for _, c := range bound(TestChanges(e), maxListed) {
		s.TestChanges = append(s.TestChanges, Clean(c))
	}
	for _, u := range bound(UncoveredRanges(e), maxListed) {
		s.Uncovered = append(s.Uncovered, Clean(u))
	}
	if e.Trend != nil {
		t := e.Trend.Survivors
		s.Trend = &t
	}
	s.Next = next(e, len(all))
	return s
}

func next(e *evidence.Evidence, survivors int) string {
	if su := e.Suite; su != nil && len(su.NewlyFailing)+len(su.BuildBroken)+len(su.PackageFailures) > 0 {
		return nextFix
	}
	if survivors > 0 {
		return nextStrengthen
	}
	if e.Verdict.Result == evidence.ResultPass {
		return nextNothing
	}
	return nextReview
}
