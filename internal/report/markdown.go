package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

const (
	maxBytes        = 60000
	maxSurvivorsMD  = 10
	maxFileRows     = 50
	maxDetailsItems = 50
)

// Markdown renders the reviewer report: the PR comment, the job summary and
// report.md. Every name taken from the repository is escaped, lists are cut
// with "… and N more", and the whole stays under 60,000 bytes.
func Markdown(e *evidence.Evidence) string {
	var b strings.Builder
	heading(&b, e)
	fmt.Fprintf(&b, "%s\n\n", runLine(e))
	signals(&b, e)
	why(&b, e)
	lookHere(&b, e)
	survivors(&b, e)
	perFile(&b, e)
	details(&b, e)
	return fit(b.String())
}

func heading(b *strings.Builder, e *evidence.Evidence) {
	n := len(e.Risk.LookHereFirst)
	if e.Verdict.Result == evidence.ResultPass || n == 0 {
		fmt.Fprintf(b, "## trysquare: %s\n", e.Verdict.Result)
		return
	}
	fmt.Fprintf(b, "## trysquare: %s, %s to look first\n", e.Verdict.Result, plural(n, "place", "places"))
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func runLine(e *evidence.Evidence) string {
	var base string
	if e.Base.Kind == evidence.BaseEmpty {
		base = "base: none (no commits to compare with)"
	} else {
		base = "base " + short(e.Base.SHA)
		// A ref that is the SHA itself, as the GitHub Action passes it,
		// adds nothing.
		if e.Base.Ref != "" && !strings.HasPrefix(e.Base.SHA, e.Base.Ref) {
			base += " (" + md(e.Base.Ref) + ")"
		}
	}
	head := "working tree"
	if e.Head.Commit != "" {
		head = short(e.Head.Commit)
	}
	if e.Head.Dirty {
		head += " (dirty)"
	}
	dur := e.FinishedAt.Sub(e.StartedAt).Round(time.Second)
	return fmt.Sprintf("%s → head %s · %s, +%d −%d · %s in %s",
		base, head, plural(len(e.Changes.Files), "file", "files"),
		e.Changes.AddedLines, e.Changes.DeletedLines, e.Verdict.Status, dur)
}

func signals(b *strings.Builder, e *evidence.Evidence) {
	b.WriteString("| Signal | Result |\n|---|---|\n")
	row := func(k, v string) { fmt.Fprintf(b, "| %s | %s |\n", k, v) }
	row("Risk", riskText(e))
	row("Tests vs base", suiteText(e))
	row("Pre-existing tests edited", editsText(e))
	row("Changed lines covered", coverageText(e))
	row("Mutants on changed lines", mutantsText(e))
	if t := e.Trend; t != nil {
		risk := "risk unchanged"
		if t.RiskBefore != t.RiskAfter {
			risk = fmt.Sprintf("risk %s → %s", t.RiskBefore, t.RiskAfter)
		}
		row("Since previous run", trendText(e, t)+" · "+risk)
	}
	b.WriteString("\n")
}

// trendText compares survivors with the previous run. A survivor that was
// not run again is never counted as fixed: the count after it is then
// unknown, or a lower bound.
func trendText(e *evidence.Evidence, t *evidence.Trend) string {
	switch {
	case t.PreviousUntested:
		return "survivors not compared: the previous run did not test mutants"
	case e.Mutation == nil:
		return "survivors not compared: this run did not test mutants"
	}
	n := len(t.Survivors.Unknown)
	if n == 0 {
		return fmt.Sprintf("survivors %d → %d", t.SurvivorsBefore, t.SurvivorsAfter)
	}
	after := "unknown"
	if t.SurvivorsAfter > 0 {
		after = fmt.Sprintf("%d or more", t.SurvivorsAfter)
	}
	return fmt.Sprintf("survivors %d → %s (%d not checked again)", t.SurvivorsBefore, after, n)
}

func riskText(e *evidence.Evidence) string {
	if e.Risk.Level == "" {
		return "not assessed"
	}
	// A low-risk reason ("test code") would mislabel a change that also
	// touches files with no finding, so it is shown only when every changed
	// file has one.
	if e.Risk.Level == evidence.LevelLow {
		found := map[string]bool{}
		for _, f := range e.Risk.Findings {
			found[f.Path] = true
		}
		for _, f := range e.Changes.Files {
			if !found[f.Path] {
				return string(e.Risk.Level)
			}
		}
	}
	var reasons []string
	seen := map[string]bool{}
	for _, f := range e.Risk.Findings {
		if f.Level == e.Risk.Level && !seen[f.Reason] && len(reasons) < 3 {
			seen[f.Reason] = true
			reasons = append(reasons, md(f.Reason))
		}
	}
	if len(reasons) == 0 {
		return string(e.Risk.Level)
	}
	return string(e.Risk.Level) + ": " + strings.Join(reasons, ", ")
}

func suiteText(e *evidence.Evidence) string {
	s := e.Suite
	if s == nil {
		return "not run"
	}
	var parts []string
	if !s.BaseAvailable {
		parts = append(parts, fmt.Sprintf("%s at head, %d passing (no base to compare)", plural(s.HeadTests, "test", "tests"), s.HeadPassing))
		if n := len(s.NewlyFailing); n > 0 {
			parts = append(parts, fmt.Sprintf("%d failing", n))
		}
	} else {
		parts = append(parts,
			fmt.Sprintf("%d added", len(s.Added)),
			fmt.Sprintf("%d removed", len(s.Removed)),
			fmt.Sprintf("%d newly failing", len(s.NewlyFailing)),
			fmt.Sprintf("%d newly skipped", len(s.NewlySkipped)))
		if n := len(s.StillFailing); n > 0 {
			parts = append(parts, fmt.Sprintf("%d still failing", n))
		}
		if n := len(s.Fixed); n > 0 {
			parts = append(parts, fmt.Sprintf("%d fixed", n))
		}
	}
	if n := len(s.Flaky); n > 0 {
		parts = append(parts, fmt.Sprintf("%d flaky", n))
	}
	if n := len(s.BuildBroken); n > 0 {
		parts = append(parts, "build broken in "+plural(n, "package", "packages"))
	}
	if n := len(s.PackageFailures); n > 0 {
		parts = append(parts, plural(n, "package", "packages")+" failed without a failing test")
	}
	return strings.Join(parts, " · ")
}

func editsText(e *evidence.Evidence) string {
	n := len(e.TestEdits)
	if n == 0 {
		return "0"
	}
	ed := e.TestEdits[0]
	name := ed.Test
	if name == "" {
		name = ed.Path
	}
	var what string
	switch ed.Kind {
	case evidence.EditAssertionsReduced:
		what = plural(ed.AssertionsBefore-ed.AssertionsAfter, "assertion", "assertions") + " fewer"
	case evidence.EditRemoved:
		what = "removed"
	case evidence.EditSkipAdded:
		what = "now skips"
	case evidence.EditTestdataChanged:
		what = "test data changed"
	default:
		what = "body changed"
	}
	text := fmt.Sprintf("%d (%s: %s", n, md(name), what)
	if n > 1 {
		text += fmt.Sprintf("; and %d more", n-1)
	}
	return text + ")"
}

func coverageText(e *evidence.Evidence) string {
	changed, covered, measured := 0, 0, false
	for _, c := range e.Coverage {
		if c.Measured {
			measured = true
			changed += c.ChangedLines
			covered += c.CoveredLines
		}
	}
	if !measured {
		return "not measured"
	}
	return fmt.Sprintf("%d of %d", covered, changed)
}

func mutantsText(e *evidence.Evidence) string {
	if e.Mutation == nil {
		return "not run"
	}
	c := e.Mutation.Counts
	parts := []string{fmt.Sprintf("%d killed", c[evidence.Killed])}
	optional := []struct {
		s     evidence.MutantStatus
		label string
	}{
		{evidence.Timeout, "timed out (counted as killed)"},
	}
	for _, o := range optional {
		if c[o.s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c[o.s], o.label))
		}
	}
	parts = append(parts, fmt.Sprintf("%d survived", c[evidence.Survived]))
	for _, o := range []struct {
		s     evidence.MutantStatus
		label string
	}{
		{evidence.NoCoverage, "not covered"},
		{evidence.CompileError, "did not compile"},
		{evidence.ToolError, "tool errors"},
		{evidence.NotRun, "not run"},
		{evidence.Ignored, "ignored"},
	} {
		if c[o.s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c[o.s], o.label))
		}
	}
	return strings.Join(parts, " · ")
}

func why(b *strings.Builder, e *evidence.Evidence) {
	var lines []string
	for _, r := range e.Verdict.Reasons {
		if r.Severity != evidence.SeverityInfo {
			lines = append(lines, fmt.Sprintf("- **%s:** %s", r.Severity, md(r.Message)))
		}
	}
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(b, "### Why %s\n%s\n\n", e.Verdict.Result, strings.Join(lines, "\n"))
}

func lineRef(path string, r evidence.LineRange) string {
	if r.Start == 0 {
		return md(path)
	}
	if r.Start == r.End {
		return fmt.Sprintf("%s:%d", md(path), r.Start)
	}
	return fmt.Sprintf("%s:%d-%d", md(path), r.Start, r.End)
}

func lookHere(b *strings.Builder, e *evidence.Evidence) {
	if len(e.Risk.LookHereFirst) == 0 {
		return
	}
	b.WriteString("### Look here first\n")
	for i, f := range e.Risk.LookHereFirst {
		reasons := make([]string, len(f.Reasons))
		for j, r := range f.Reasons {
			reasons[j] = md(r)
		}
		fmt.Fprintf(b, "%d. %s: %s\n", i+1, lineRef(f.Path, f.Lines), strings.Join(reasons, ", "))
	}
	b.WriteString("\n")
}

func survivors(b *strings.Builder, e *evidence.Evidence) {
	all := Survivors(e)
	if len(all) == 0 {
		return
	}
	b.WriteString("### Surviving mutants\n")
	for i, m := range all {
		if i == maxSurvivorsMD {
			fmt.Fprintf(b, "- … and %d more\n", len(all)-maxSurvivorsMD)
			break
		}
		before, after, ok := lineChange(m)
		if ok {
			fmt.Fprintf(b, "- %s:%d  %s → %s\n", md(m.Path), m.Line, code(before), code(after))
		} else {
			fmt.Fprintf(b, "- %s:%d  %s (%s → %s)\n", md(m.Path), m.Line, code(shorten(strings.TrimSpace(m.Snippet), 160)), code(before), code(after))
		}
		fmt.Fprintf(b, "  ran %s; none failed\n", md(testsRun(m)))
		if m.Hint != "" {
			fmt.Fprintf(b, "  hint: %s\n", md(m.Hint))
		}
	}
	b.WriteString("\n")
}

func perFile(b *strings.Builder, e *evidence.Evidence) {
	cov := map[string]evidence.FileCoverage{}
	for _, c := range e.Coverage {
		cov[c.Path] = c
	}
	type tally struct{ killed, run int }
	muts := map[string]*tally{}
	if e.Mutation != nil {
		for _, m := range e.Mutation.Mutants {
			t := muts[m.Path]
			if t == nil {
				t = &tally{}
				muts[m.Path] = t
			}
			switch m.Status {
			case evidence.Killed, evidence.Timeout:
				t.killed++
				t.run++
			case evidence.Survived:
				t.run++
			}
		}
	}
	var rows []string
	for _, f := range e.Changes.Files {
		c, hasCov := cov[f.Path]
		t := muts[f.Path]
		if !hasCov && t == nil {
			continue
		}
		changed, covered, mutants := f.AddedLines, "—", "—"
		if hasCov {
			changed = c.ChangedLines
			if c.Measured {
				covered = fmt.Sprint(c.CoveredLines)
			}
		}
		if t != nil && t.run > 0 {
			mutants = fmt.Sprintf("%d / %d", t.killed, t.run)
		}
		rows = append(rows, fmt.Sprintf("| %s | %d | %s | %s |", md(f.Path), changed, covered, mutants))
	}
	if len(rows) == 0 {
		return
	}
	b.WriteString("### What was verified, per file\n| File | Changed lines | Covered | Mutants killed / run |\n|---|---|---|---|\n")
	for i, r := range rows {
		if i == maxFileRows {
			break
		}
		b.WriteString(r + "\n")
	}
	if len(rows) > maxFileRows {
		fmt.Fprintf(b, "\n… and %d more files\n", len(rows)-maxFileRows)
	}
	b.WriteString("\n")
}

func detailsBlock(b *strings.Builder, title string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "<details><summary>%s</summary>\n\n", title)
	for i, it := range items {
		if i == maxDetailsItems {
			fmt.Fprintf(b, "- … and %d more\n", len(items)-maxDetailsItems)
			break
		}
		fmt.Fprintf(b, "- %s\n", it)
	}
	b.WriteString("\n</details>\n\n")
}

func details(b *strings.Builder, e *evidence.Evidence) {
	var changes []string
	for _, c := range TestChanges(e) {
		changes = append(changes, md(c))
	}
	detailsBlock(b, "Test changes", changes)

	var notChecked []string
	for _, n := range e.NotChecked {
		notChecked = append(notChecked, md(n))
	}
	if m := e.Mutation; m != nil {
		notChecked = append(notChecked, notRunReasons(m)...)
		for _, s := range m.Suppressions {
			added := ""
			if s.AddedInChange {
				added = " (added in this change)"
			}
			notChecked = append(notChecked, fmt.Sprintf("%s:%d suppressed with trysquare:ignore: %s%s", md(s.Path), s.Line, md(s.Reason), added))
		}
	}
	for _, u := range UncoveredRanges(e) {
		notChecked = append(notChecked, md(u)+": not covered by any test")
	}
	if e.Suite == nil {
		notChecked = append(notChecked, "tests were not run")
	}
	if e.Mutation == nil {
		notChecked = append(notChecked, "mutation testing was not run")
	}
	detailsBlock(b, "What was not checked", notChecked)

	run := []string{"run " + md(e.RunID)}
	if e.Head.Fingerprint != "" {
		run = append(run, "head fingerprint "+md(e.Head.Fingerprint))
	}
	run = append(run, "schema "+md(e.Schema))
	detailsBlock(b, "Run", run)
}

// fit keeps the report under maxBytes, cutting at a line and closing any
// open details block.
func fit(s string) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := s[:maxBytes-200]
	if i := strings.LastIndexByte(cut, '\n'); i >= 0 {
		cut = cut[:i+1]
	}
	if strings.Count(cut, "<details>") > strings.Count(cut, "</details>") {
		cut += "\n</details>\n"
	}
	return cut + "\n… report truncated; the full record is in evidence.json\n"
}

// notRunReasons is one line per distinct reason mutants were not run, in
// order of first appearance.
func notRunReasons(m *evidence.Mutation) []string {
	count := map[string]int{}
	var order []string
	for _, mu := range m.Mutants {
		if mu.Status != evidence.NotRun {
			continue
		}
		r := mu.Reason
		if r == "" {
			r = "no reason recorded"
		}
		if count[r] == 0 {
			order = append(order, r)
		}
		count[r]++
	}
	var out []string
	for _, r := range order {
		out = append(out, fmt.Sprintf("%s not run: %s", plural(count[r], "mutant", "mutants"), md(r)))
	}
	return out
}
