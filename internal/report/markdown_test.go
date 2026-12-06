package report

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestMarkdownGolden(t *testing.T) {
	for name, e := range map[string]*evidence.Evidence{
		"warn_full":       warnFull(),
		"fail_regression": failRegression(),
		"no_base_pass":    noBasePass(),
	} {
		t.Run(name, func(t *testing.T) {
			got := Markdown(e)
			path := filepath.Join("testdata", name+".golden.md")
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run go test ./internal/report -update)", err)
			}
			if got != string(want) {
				t.Errorf("Markdown differs from %s; got:\n%s", path, got)
			}
		})
	}
}

func TestMarkdownHeadings(t *testing.T) {
	cases := []struct {
		e    *evidence.Evidence
		want []string
	}{
		{warnFull(), []string{"## trysquare: warn, 2 places to look first\n", "base 3f2a1c9 (origin/main) → head 9b7e4d2", "+142 −37", "complete in 1m48s", "| Changed lines covered | 41 of 43 |", "survivors 5 → 2", "### Surviving mutants", "`if expiry < now {` → `if expiry <= now {`", "ran 14 tests in package auth; none failed"}},
		{failRegression(), []string{"## trysquare: fail\n", "1 newly failing", "(dirty)"}},
		{noBasePass(), []string{"## trysquare: pass\n", "base: none (no commits to compare with)"}},
	}
	for _, c := range cases {
		md := Markdown(c.e)
		for _, w := range c.want {
			if !strings.Contains(md, w) {
				t.Errorf("%s report lacks %q:\n%s", c.e.RunID, w, md)
			}
		}
	}
}

func TestMarkdownBounded(t *testing.T) {
	e := warnFull()
	e.Mutation.Mutants = nil
	for i := 0; i < 500; i++ {
		e.Mutation.Mutants = append(e.Mutation.Mutants, survivor(fmt.Sprintf("m_%04d", i), fmt.Sprintf("pkg%03d/file_with_a_rather_long_name_%03d.go", i, i), 10+i, "\tif aVeryLongVariableName < anotherVeryLongVariableName && somethingElse {", "<", "<="))
		e.Changes.Files = append(e.Changes.Files, evidence.FileChange{Path: fmt.Sprintf("pkg%03d/file_with_a_rather_long_name_%03d.go", i, i), Status: evidence.StatusAdded, AddedLines: 30})
		e.NotChecked = append(e.NotChecked, fmt.Sprintf("something not checked number %d with a long explanation attached", i))
	}
	e.Mutation.Counts[evidence.Survived] = 500
	md := Markdown(e)
	if len(md) > 60000 {
		t.Fatalf("report is %d bytes, over 60000", len(md))
	}
	if !strings.Contains(md, "… and 490 more") {
		t.Fatalf("survivor list not truncated with a count")
	}
}

func TestMarkdownEscapesHostileNames(t *testing.T) {
	e := warnFull()
	hostile := "evil|name`<img src=x onerror=alert(1)>\u202egnp.go\n## fake heading"
	e.Changes.Files[0].Path = hostile
	e.Coverage[0].Path = hostile
	e.Risk.LookHereFirst[0].Path = hostile
	e.Mutation.Mutants[0].Path = hostile
	e.Mutation.Mutants[0].Snippet = "x := \"`|</details>\""
	md := Markdown(e)
	unescaped := strings.ReplaceAll(md, `\<`, "")
	for _, bad := range []string{"<img", "\u202e", "\n## fake heading"} {
		if strings.Contains(unescaped, bad) {
			t.Errorf("report contains raw %q", bad)
		}
	}
	if !strings.Contains(md, "`` x := \"`|</details>\" ``") {
		t.Errorf("snippet with a backtick is not fenced with a longer run of backticks")
	}
	for _, line := range strings.Split(md, "\n") {
		if strings.Contains(line, "evil") && strings.HasPrefix(line, "|") {
			if n := strings.Count(line, "|") - strings.Count(line, `\|`); n != 5 {
				t.Errorf("table row has %d unescaped pipes, want 5: %s", n, line)
			}
		}
	}
}

func TestNotRunReasonsAreReported(t *testing.T) {
	e := noBasePass()
	e.Mutation = &evidence.Mutation{Complete: true, MaxPerRun: 40, Counts: map[evidence.MutantStatus]int{evidence.NotRun: 3},
		Mutants: []evidence.Mutant{
			{ID: "m_1", Path: "a.go", Line: 1, Status: evidence.NotRun, Reason: "the package does not build"},
			{ID: "m_2", Path: "a.go", Line: 2, Status: evidence.NotRun, Reason: "the package does not build"},
			{ID: "m_3", Path: "b.go", Line: 1, Status: evidence.NotRun, Reason: "over the limit of 40 mutants per run"},
		}}
	md := Markdown(e)
	if !strings.Contains(md, "2 mutants not run: the package does not build") || !strings.Contains(md, "1 mutant not run: over the limit of 40 mutants per run") {
		t.Fatalf("not-run reasons missing:\n%s", md)
	}
}

// A base given as a SHA (as the GitHub Action passes it) is not repeated as
// its own label.
func TestBaseGivenAsSHAIsNotRepeated(t *testing.T) {
	for _, c := range []struct {
		ref, want, notWant string
	}{
		{"d9a77980fef4cf09abdca9fc2bd490835f8e1b2c", "base d9a7798 → head", "(d9a7798"},
		{"d9a7798", "base d9a7798 → head", "(d9a7798"},
		{"origin/main", "base d9a7798 (origin/main) → head", ""},
	} {
		e := warnFull()
		e.Base.SHA = "d9a77980fef4cf09abdca9fc2bd490835f8e1b2c"
		e.Base.Ref = c.ref
		got := Markdown(e)
		if !strings.Contains(got, c.want) || (c.notWant != "" && strings.Contains(got, c.notWant)) {
			t.Errorf("ref %q: got header %q, want it to contain %q", c.ref, strings.SplitN(got, "\n", 3)[1], c.want)
		}
	}
}

// A survivor that was not run again (time limit, --no-mutation) is not shown
// as fixed: "survivors 1 → 0" alone would read as a fix.
// A survivor that was not run again is not a fix: the count after it is
// unknown, or a lower bound.
func TestTrendSaysWhatWasNotRechecked(t *testing.T) {
	for _, c := range []struct {
		before, after int
		unknown       []string
		want          string
	}{
		{1, 0, []string{"m_1"}, "survivors 1 → unknown (1 not checked again)"},
		{3, 1, []string{"m_1", "m_2"}, "survivors 3 → 1 or more (2 not checked again)"},
		{1, 0, nil, "survivors 1 → 0"},
	} {
		e := warnFull()
		e.Trend = &evidence.Trend{
			SurvivorsBefore: c.before, SurvivorsAfter: c.after, RiskBefore: "high", RiskAfter: "high",
			Survivors: evidence.SurvivorTrend{Unknown: c.unknown},
		}
		got := Markdown(e)
		want := "| Since previous run | " + c.want + " · risk unchanged |"
		if !strings.Contains(got, want) {
			t.Errorf("got:\n%s\nwant a row %q", got, want)
		}
	}
}

func TestTrendWhenThisRunDidNotTestMutants(t *testing.T) {
	e := warnFull()
	e.Mutation = nil
	e.Trend = &evidence.Trend{
		SurvivorsBefore: 2, RiskBefore: "high", RiskAfter: "high",
		Survivors: evidence.SurvivorTrend{Unknown: []string{"m_1", "m_2"}},
	}
	got := Markdown(e)
	want := "| Since previous run | survivors not compared: this run did not test mutants · risk unchanged |"
	if !strings.Contains(got, want) {
		t.Errorf("got:\n%s\nwant a row %q", got, want)
	}
}

func TestTrendAfterRunWithoutMutation(t *testing.T) {
	e := warnFull()
	e.Trend = &evidence.Trend{SurvivorsAfter: 1, RiskBefore: "high", RiskAfter: "high", PreviousUntested: true}
	got := Markdown(e)
	want := "| Since previous run | survivors not compared: the previous run did not test mutants · risk unchanged |"
	if !strings.Contains(got, want) {
		t.Errorf("got:\n%s\nwant a row %q", got, want)
	}
}

// A low-risk reason is shown only when it describes the whole change, so a
// change to code plus its test is not summed up as "test code".
func TestLowRiskReasonCoversTheWholeChange(t *testing.T) {
	for _, c := range []struct {
		files []string
		want  string
	}{
		{[]string{"pricing.go", "pricing_test.go"}, "| Risk | low |"},
		{[]string{"pricing_test.go"}, "| Risk | low: test code |"},
	} {
		e := warnFull()
		e.Changes.Files = nil
		for _, f := range c.files {
			e.Changes.Files = append(e.Changes.Files, evidence.FileChange{Path: f})
		}
		e.Risk.Level = evidence.LevelLow
		e.Risk.Findings = []evidence.Finding{{Kind: "test-code", Level: evidence.LevelLow, Path: "pricing_test.go", Reason: "test code"}}
		if got := Markdown(e); !strings.Contains(got, c.want+"\n") {
			t.Errorf("files %v: want a row %q in:\n%s", c.files, c.want, got)
		}
	}
}

// The heading counts the places listed under "Look here first".
func TestHeadingCountsPlacesToLook(t *testing.T) {
	e := warnFull()
	got := strings.SplitN(Markdown(e), "\n", 2)[0]
	want := fmt.Sprintf("## trysquare: warn, %d places to look first", len(e.Risk.LookHereFirst))
	if got != want {
		t.Errorf("heading %q, want %q", got, want)
	}
}
