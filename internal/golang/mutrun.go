package golang

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/golang/mutate"
	"github.com/ravistakumar/trysquare/internal/gotool"
	"github.com/ravistakumar/trysquare/internal/procx"
)

// MutationInput is what RunMutation needs.
type MutationInput struct {
	WS          *Workspace
	Changes     evidence.ChangeSet
	Order       []string        // paths in risk order
	Prefer      map[string]bool // mutant IDs that survived last run: planned first
	MaxPerRun   int
	Flags       []string
	TestTimeout time.Duration // for the baseline run; default 10m
	WorkDir     string        // scratch for overlays and mutated files
	Deadline    time.Time
	Disabled    map[string]bool // operators
	Progress    func(done, total int)
}

const (
	minMutantTimeout = 5 * time.Second
	hardKillGrace    = 10 * time.Second
	canaryText       = "\n}}} trysquare canary\n"
	killedByPackage  = "(package exited with failure)"
)

// mutFile is one changed file that mutants are drawn from.
type mutFile struct {
	path    string
	pkg     *Package
	src     []byte
	lines   []string
	changed []int
	res     mutate.FileResult
}

// pkgState is what the baseline and canary runs found for one package.
type pkgState struct {
	runner    gotool.Runner
	usable    bool   // baseline built and ran
	reason    string // why not, when !usable
	canaryOK  bool
	canaryWhy string
	cov       map[string]map[int]bool
	skip      []string // tests that fail without any mutant
	timeout   time.Duration
	hard      time.Duration
}

// RunMutation runs mutants on the changed lines of the workspace's Go
// packages and measures coverage of those lines.
func RunMutation(ctx context.Context, in MutationInput) (*evidence.Mutation, []evidence.FileCoverage, error) {
	if in.MaxPerRun <= 0 {
		in.MaxPerRun = 40
	}
	if in.TestTimeout <= 0 {
		in.TestTimeout = 10 * time.Minute
	}
	if in.Progress == nil {
		in.Progress = func(int, int) {}
	}
	work, err := filepath.Abs(in.WorkDir)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, nil, err
	}
	in.WorkDir = work

	m := &evidence.Mutation{Complete: true, MaxPerRun: in.MaxPerRun, Mutants: []evidence.Mutant{}, Counts: map[evidence.MutantStatus]int{}}
	var coverage []evidence.FileCoverage
	files, byPkg := collectFiles(in, m, &coverage)

	pkgs := make([]string, 0, len(byPkg))
	for p := range byPkg {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)
	states := map[string]*pkgState{}
	for _, p := range pkgs {
		st, err := prepare(ctx, in, byPkg[p])
		if err != nil {
			return nil, nil, err
		}
		states[p] = st
		if len(st.skip) > 0 {
			m.ToolErrors = append(m.ToolErrors, fmt.Sprintf("%s: %s fail without any mutant and were skipped: %s",
				p, pluralWord(len(st.skip), "test", "tests"), strings.Join(st.skip, ", ")))
		}
		if st.usable && !st.canaryOK {
			m.ToolErrors = append(m.ToolErrors, fmt.Sprintf("%s: overlay not applied (%s)", p, st.canaryWhy))
		}
	}

	// Sort lines into: not runnable, not covered, and eligible to run.
	eligible := map[string][]int{}
	for _, f := range files {
		st := states[f.pkg.ImportPath]
		fc := evidence.FileCoverage{Path: f.path, Measured: st.usable}
		if !st.usable {
			fc.Reason = st.reason
		}
		for _, l := range f.changed {
			covered, inProfile := st.cov[f.path][l]
			if st.usable && inProfile {
				fc.ChangedLines++
				if covered {
					fc.CoveredLines++
				} else {
					fc.Uncovered = append(fc.Uncovered, evidence.LineRange{Start: l, End: l})
				}
			}
			cands := f.res.Candidates[l]
			if len(cands) == 0 {
				continue
			}
			switch {
			case !st.usable:
				m.Mutants = append(m.Mutants, record(f, cands[0], evidence.NotRun, st.reason))
			case !st.canaryOK:
				m.Mutants = append(m.Mutants, record(f, cands[0], evidence.ToolError, "overlay not applied"))
			case !covered:
				m.Mutants = append(m.Mutants, record(f, cands[0], evidence.NoCoverage, "no test executes this line"))
			default:
				eligible[f.path] = append(eligible[f.path], l)
			}
		}
		fc.Uncovered = mergeRanges(fc.Uncovered)
		coverage = append(coverage, fc)
	}

	plan, rest := selectLines(in, files, eligible)
	byPath := map[string]*mutFile{}
	for _, f := range files {
		byPath[f.path] = f
	}
	for i, pl := range plan {
		f := byPath[pl.path]
		cands := f.res.Candidates[pl.line]
		if time.Now().After(in.Deadline) && !in.Deadline.IsZero() {
			m.Complete = false
			m.Mutants = append(m.Mutants, record(f, cands[0], evidence.NotRun, "the run reached its time limit"))
			continue
		}
		var mu evidence.Mutant
		for j, c := range cands {
			mu, err = runMutant(ctx, in, states[f.pkg.ImportPath], f, c)
			if err != nil {
				return nil, nil, err
			}
			if mu.Status != evidence.CompileError || j == len(cands)-1 {
				break
			}
		}
		m.Mutants = append(m.Mutants, mu)
		in.Progress(i+1, len(plan))
	}
	for _, pl := range rest {
		f := byPath[pl.path]
		m.Mutants = append(m.Mutants, record(f, f.res.Candidates[pl.line][0], evidence.NotRun,
			fmt.Sprintf("over the limit of %d mutants per run", in.MaxPerRun)))
	}

	sort.SliceStable(m.Mutants, func(i, j int) bool {
		a, b := m.Mutants[i], m.Mutants[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Line < b.Line
	})
	for _, mu := range m.Mutants {
		m.Counts[mu.Status]++
	}
	if d := m.Counts[evidence.Killed] + m.Counts[evidence.Timeout] + m.Counts[evidence.Survived]; d > 0 {
		s := float64(m.Counts[evidence.Killed]+m.Counts[evidence.Timeout]) / float64(d)
		m.Score = &s
	}
	return m, coverage, nil
}

func pluralWord(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func mergeRanges(rs []evidence.LineRange) []evidence.LineRange {
	var lines []int
	for _, r := range rs {
		lines = append(lines, r.Start)
	}
	return evidence.Ranges(lines)
}

// collectFiles finds the changed, non-test Go files of workspace packages
// and their candidates; files that cannot be mutated are recorded as
// skipped.
func collectFiles(in MutationInput, m *evidence.Mutation, coverage *[]evidence.FileCoverage) ([]*mutFile, map[string][]*mutFile) {
	var files []*mutFile
	byPkg := map[string][]*mutFile{}
	skip := func(p, reason string) {
		m.Skipped = append(m.Skipped, evidence.SkippedFile{Path: p, Reason: reason})
		*coverage = append(*coverage, evidence.FileCoverage{Path: p, Reason: reason})
	}
	for _, fc := range in.Changes.Files {
		if fc.Status == evidence.StatusDeleted || fc.Binary || !strings.HasSuffix(fc.Path, ".go") || strings.HasSuffix(fc.Path, "_test.go") {
			continue
		}
		if len(fc.Added) == 0 {
			continue
		}
		pkg := in.WS.PackageOf(fc.Path)
		base := path.Base(fc.Path)
		switch {
		case pkg == nil || strings.Contains("/"+fc.Path, "/testdata/"):
			skip(fc.Path, "not part of a Go package")
			continue
		case slices.Contains(pkg.CgoFiles, base):
			skip(fc.Path, "uses cgo")
			continue
		case slices.Contains(pkg.IgnoredGoFiles, base):
			skip(fc.Path, "excluded by build constraints on this platform")
			continue
		case !slices.Contains(pkg.GoFiles, base):
			skip(fc.Path, "not part of the package build")
			continue
		}
		src, err := os.ReadFile(filepath.Join(in.WS.Root, filepath.FromSlash(fc.Path)))
		if err != nil {
			skip(fc.Path, "unreadable: "+err.Error())
			continue
		}
		res := mutate.Candidates(fc.Path, src, fc.Added)
		if res.Skipped != "" {
			skip(fc.Path, res.Skipped)
			continue
		}
		changed := map[int]bool{}
		for _, l := range evidence.Lines(fc.Added) {
			changed[l] = true
		}
		for _, s := range res.Suppressions {
			if changed[s.Line] { // unchanged lines are never mutated anyway
				m.Suppressions = append(m.Suppressions, evidence.Suppression{Path: fc.Path, Line: s.Line, Reason: s.Reason, AddedInChange: true})
			}
		}
		if len(in.Disabled) > 0 {
			for l, cs := range res.Candidates {
				kept := cs[:0]
				for _, c := range cs {
					if !in.Disabled[c.Operator] {
						kept = append(kept, c)
					}
				}
				if len(kept) == 0 {
					delete(res.Candidates, l)
				} else {
					res.Candidates[l] = kept
				}
			}
		}
		f := &mutFile{path: fc.Path, pkg: pkg, src: src, lines: strings.Split(string(src), "\n"), changed: evidence.Lines(fc.Added), res: res}
		files = append(files, f)
		byPkg[pkg.ImportPath] = append(byPkg[pkg.ImportPath], f)
	}
	return files, byPkg
}

// prepare runs a package's baseline (tests with coverage, no mutant) and
// its canary (an overlay that cannot compile).
func prepare(ctx context.Context, in MutationInput, files []*mutFile) (*pkgState, error) {
	pkg := files[0].pkg
	st := &pkgState{runner: gotool.Runner{Dir: filepath.Join(in.WS.Root, filepath.FromSlash(pkg.ModuleDir))}, cov: map[string]map[int]bool{}}
	dir, err := os.MkdirTemp(in.WorkDir, "baseline-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	profile := filepath.Join(dir, "cover.out")
	args := append([]string{"-count=1", "-vet=off", "-covermode=" + coverMode(in.Flags), "-coverprofile=" + profile, "-timeout", in.TestTimeout.String()}, in.Flags...)
	started := time.Now()
	evs, _, stderr, err := st.runner.Test(ctx, append(args, pkg.ImportPath))
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	wall := time.Since(started)
	r := gotool.Collect(evs)[pkg.ImportPath]
	switch {
	case r == nil || r.BuildFailed:
		st.reason = "the package does not build"
		if r == nil && len(stderr) > 0 {
			st.reason += ": " + firstLine(string(stderr))
		}
		return st, nil
	case r.TimedOut:
		st.reason = "the package's tests time out without any mutant"
		return st, nil
	}
	for name, t := range r.Tests {
		if t.Outcome == gotool.Fail || t.Outcome == gotool.Interrupted {
			st.skip = append(st.skip, name)
		}
	}
	sort.Strings(st.skip)
	if r.Outcome == gotool.Fail && len(st.skip) == 0 {
		st.reason = "the package's tests fail without any mutant"
		return st, nil
	}
	st.usable = true
	if f, err := os.Open(profile); err == nil {
		st.cov, err = ParseProfile(f, in.WS)
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	st.timeout = max(minMutantTimeout, time.Duration(4*r.Elapsed*float64(time.Second)))
	st.hard = st.timeout + hardKillGrace + wall

	// Canary: a file that cannot compile must fail to build through the
	// overlay, or the overlay is not reaching the compiler.
	canary := files[0]
	cdir, err := os.MkdirTemp(in.WorkDir, "canary-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(cdir)
	ovl, err := writeOverlay(cdir, in.WS, canary.path, append(append([]byte(nil), canary.src...), canaryText...))
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, st.hard)
	defer cancel()
	evs, res, stderr, err := st.runner.Test(cctx, append([]string{"-count=1", "-vet=off", "-run", "^$", "-overlay=" + ovl}, pkg.ImportPath))
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	status, why, _ := Classify(pkg.ImportPath, evs, res, stderr)
	st.canaryOK = status == evidence.CompileError
	if !st.canaryOK {
		st.canaryWhy = fmt.Sprintf("a canary that cannot compile came back %s", status)
		if why != "" {
			st.canaryWhy += ": " + why
		}
	}
	return st, nil
}

// writeOverlay writes content as the replacement for rel and an overlay
// file naming it, and returns the overlay file's path.
func writeOverlay(dir string, ws *Workspace, rel string, content []byte) (string, error) {
	mutated := filepath.Join(dir, path.Base(rel))
	if err := os.WriteFile(mutated, content, 0o644); err != nil {
		return "", err
	}
	b, err := json.Marshal(map[string]map[string]string{"Replace": {filepath.Join(ws.Root, filepath.FromSlash(rel)): mutated}})
	if err != nil {
		return "", err
	}
	ovl := filepath.Join(dir, "overlay.json")
	return ovl, os.WriteFile(ovl, b, 0o644)
}

type plannedLine struct {
	path string
	line int
}

// selectLines plans which eligible lines get a mutant run: lines holding a
// previous survivor first, then round-robin over files in risk order, top
// to bottom, up to MaxPerRun. The rest are returned unplanned.
func selectLines(in MutationInput, files []*mutFile, eligible map[string][]int) (plan, rest []plannedLine) {
	var order []string
	seen := map[string]bool{}
	for _, p := range in.Order {
		if len(eligible[p]) > 0 && !seen[p] {
			seen[p] = true
			order = append(order, p)
		}
	}
	var others []string
	for p := range eligible {
		if !seen[p] {
			others = append(others, p)
		}
	}
	sort.Strings(others)
	order = append(order, others...)

	byPath := map[string]*mutFile{}
	for _, f := range files {
		byPath[f.path] = f
	}
	taken := map[plannedLine]bool{}
	take := func(pl plannedLine) {
		taken[pl] = true
		plan = append(plan, pl)
	}
	for _, p := range order {
		for _, l := range eligible[p] {
			if len(plan) >= in.MaxPerRun {
				break
			}
			for _, c := range byPath[p].res.Candidates[l] {
				if in.Prefer[c.ID] {
					take(plannedLine{p, l})
					break
				}
			}
		}
	}
	next := map[string]int{}
	for len(plan) < in.MaxPerRun {
		progressed := false
		for _, p := range order {
			if len(plan) >= in.MaxPerRun {
				break
			}
			for next[p] < len(eligible[p]) {
				pl := plannedLine{p, eligible[p][next[p]]}
				next[p]++
				if !taken[pl] {
					take(pl)
					progressed = true
					break
				}
			}
		}
		if !progressed {
			break
		}
	}
	for _, p := range order {
		for _, l := range eligible[p] {
			if pl := (plannedLine{p, l}); !taken[pl] {
				rest = append(rest, pl)
			}
		}
	}
	return plan, rest
}

// record describes a candidate as a mutant with the given outcome.
func record(f *mutFile, c mutate.Candidate, status evidence.MutantStatus, reason string) evidence.Mutant {
	snippet := ""
	if c.Line-1 < len(f.lines) {
		snippet = strings.TrimSuffix(f.lines[c.Line-1], "\r")
	}
	mu := evidence.Mutant{
		ID: c.ID, Path: f.path, Package: f.pkg.ImportPath, Operator: c.Operator,
		Original: c.Original, Replacement: c.Replacement,
		Line: c.Line, Col: c.Col, EndLine: c.EndLine, EndCol: c.EndCol,
		Status: status, Reason: reason, Snippet: snippet,
	}
	if status == evidence.Survived || status == evidence.NoCoverage {
		mu.Hint = mutate.Hint(c)
	}
	return mu
}

// runMutant builds and tests one mutant through an overlay.
func runMutant(ctx context.Context, in MutationInput, st *pkgState, f *mutFile, c mutate.Candidate) (evidence.Mutant, error) {
	dir := filepath.Join(in.WorkDir, c.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return evidence.Mutant{}, err
	}
	defer os.RemoveAll(dir)
	ovl, err := writeOverlay(dir, in.WS, f.path, mutate.Apply(f.src, c))
	if err != nil {
		return evidence.Mutant{}, err
	}
	args := []string{"-count=1", "-vet=off", "-failfast", "-timeout", st.timeout.String(), "-overlay=" + ovl}
	args = append(args, in.Flags...)
	if len(st.skip) > 0 {
		args = append(args, "-skip", RunPattern(st.skip))
	}
	args = append(args, f.pkg.ImportPath)

	rctx, cancel := context.WithTimeout(ctx, st.hard)
	defer cancel()
	started := time.Now()
	evs, res, stderr, err := st.runner.Test(rctx, args)
	if err != nil {
		return evidence.Mutant{}, err
	}
	if ctx.Err() != nil {
		return evidence.Mutant{}, ctx.Err()
	}
	if res.Killed && !errors.Is(rctx.Err(), context.DeadlineExceeded) {
		res.Killed = false
	}
	status, reason, killedBy := Classify(f.pkg.ImportPath, evs, res, stderr)
	mu := record(f, c, status, reason)
	mu.KilledBy = killedBy
	mu.DurationMS = time.Since(started).Milliseconds()
	if r := gotool.Collect(evs)[f.pkg.ImportPath]; r != nil {
		mu.TestsRun = len(r.Tests)
	}
	return mu, nil
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// Classify decides a mutant's outcome from its test run, on positive
// evidence only: anything it cannot account for is a tool error.
func Classify(pkg string, events []gotool.Event, res procx.Result, stderr []byte) (evidence.MutantStatus, string, []string) {
	r := gotool.Collect(events)[pkg]
	if r != nil && r.BuildFailed {
		return evidence.CompileError, firstLine(r.BuildOutput), nil
	}
	if res.Killed {
		return evidence.Timeout, "stopped after the hard time limit", nil
	}
	if r != nil && r.TimedOut {
		return evidence.Timeout, "the tests timed out", nil
	}
	if r != nil && r.Ran {
		var failed []string
		for name, t := range r.Tests {
			if t.Outcome == gotool.Fail {
				failed = append(failed, name)
			}
		}
		sort.Strings(failed)
		switch {
		case len(failed) > 0:
			return evidence.Killed, "", failed
		case r.Outcome == gotool.Fail:
			return evidence.Killed, "", []string{killedByPackage}
		case r.Outcome == gotool.Pass:
			return evidence.Survived, "", nil
		}
	}
	why := firstLine(string(stderr))
	if why == "" {
		for _, e := range events {
			if e.Action == "text" && strings.TrimSpace(e.Output) != "" {
				why = strings.TrimSpace(e.Output)
				break
			}
		}
	}
	if why == "" {
		why = "go test gave no result for the package"
	}
	return evidence.ToolError, why, nil
}

// coverMode is "set", or "atomic" when the flags turn on the race
// detector, which accepts no other mode.
func coverMode(flags []string) string {
	mode := "set"
	for _, f := range flags {
		name, val, hasVal := strings.Cut(strings.TrimLeft(f, "-"), "=")
		if name == "race" {
			mode = "set"
			if !hasVal || val == "true" || val == "1" {
				mode = "atomic"
			}
		}
	}
	return mode
}
