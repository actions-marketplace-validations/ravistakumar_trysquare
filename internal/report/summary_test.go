package report

import (
	"fmt"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

func TestSummarizeSurvivors(t *testing.T) {
	e := warnFull()
	e.Mutation.Mutants = nil
	// 12 survivors, out of order.
	for i := 11; i >= 0; i-- {
		path := fmt.Sprintf("p%d/a.go", i%3)
		e.Mutation.Mutants = append(e.Mutation.Mutants, survivor(fmt.Sprintf("m_%02d", i), path, 100-i, "\tif a < b {", "<", "<="))
	}
	e.Mutation.Counts[evidence.Survived] = 12
	s := Summarize(e, 10)
	if len(s.Survivors) != 10 || s.MoreSurvivors != 2 {
		t.Fatalf("got %d survivors and %d more, want 10 and 2", len(s.Survivors), s.MoreSurvivors)
	}
	for i := 1; i < len(s.Survivors); i++ {
		a, b := s.Survivors[i-1], s.Survivors[i]
		if a.File > b.File || (a.File == b.File && a.Line > b.Line) {
			t.Fatalf("survivors not ordered by path then line: %+v before %+v", a, b)
		}
	}
	first := s.Survivors[0]
	if first.Change != "if a < b { -> if a <= b {" {
		t.Errorf("Change = %q", first.Change)
	}
	if first.TestsRun != "14 tests in package p0" {
		t.Errorf("TestsRun = %q", first.TestsRun)
	}
	if first.Hint == "" || first.ID == "" {
		t.Errorf("hint or id missing: %+v", first)
	}
}

func TestSummarizeFields(t *testing.T) {
	s := Summarize(warnFull(), 10)
	if s.RunID != "run_20261205T181203Z_9b7e" || s.Status != "complete" || s.Verdict != "warn" {
		t.Errorf("header fields wrong: %+v", s)
	}
	if s.Risk != evidence.LevelHigh || s.Mutants[evidence.Killed] != 19 || s.Mutants[evidence.Survived] != 2 {
		t.Errorf("risk or counts wrong: %+v", s)
	}
	if len(s.Reasons) == 0 || s.Reasons[0] == "" {
		t.Errorf("reasons missing: %v", s.Reasons)
	}
	if len(s.Uncovered) != 1 || s.Uncovered[0] != "store/wal.go:124-125" {
		t.Errorf("Uncovered = %v", s.Uncovered)
	}
	if s.Trend == nil || len(s.Trend.Fixed) != 3 {
		t.Errorf("Trend = %+v", s.Trend)
	}
	if len(s.TestChanges) == 0 {
		t.Errorf("TestChanges empty")
	}
	if s.Next != "Strengthen tests to kill the survivors, then call verify again. Editing or removing existing tests is detected and reported." {
		t.Errorf("Next = %q", s.Next)
	}
	if got := Summarize(failRegression(), 10).Next; got != "Fix the newly failing tests, then call verify again." {
		t.Errorf("fail Next = %q", got)
	}
	if got := Summarize(noBasePass(), 10).Next; got != "Nothing to fix. Use get_evidence for the PR description." {
		t.Errorf("pass Next = %q", got)
	}
}

func TestClean(t *testing.T) {
	if got := Clean("a\x1b[31mb\u202ec"); got != `a\x1b[31mb\u202ec` {
		t.Errorf("Clean = %q", got)
	}
}

func TestTestChangesListNewTestsWithoutAssertions(t *testing.T) {
	e := warnFull()
	e.Unasserted = []evidence.TestAt{{Path: "calc/more_test.go", Test: "TestAddRuns", Line: 5}}
	found := false
	for _, c := range TestChanges(e) {
		found = found || c == "asserts nothing: calc/more_test.go:5 TestAddRuns"
	}
	if !found {
		t.Fatalf("test changes %q lack the new test without assertions", TestChanges(e))
	}
}
