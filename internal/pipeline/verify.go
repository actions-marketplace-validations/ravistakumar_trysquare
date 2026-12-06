package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/gitx"
	"github.com/ravistakumar/trysquare/internal/golang"
	"github.com/ravistakumar/trysquare/internal/golang/testscan"
	"github.com/ravistakumar/trysquare/internal/gotool"
	"github.com/ravistakumar/trysquare/internal/report"
	"github.com/ravistakumar/trysquare/internal/risk"
	"github.com/ravistakumar/trysquare/internal/store"
	"github.com/ravistakumar/trysquare/internal/suitediff"
	"github.com/ravistakumar/trysquare/internal/verdict"
)

// verify runs the full pipeline after prepare: snapshots, test suites on
// base and head, verdict, report and bundle.
func (r *run) verify(ctx context.Context) error {
	e := r.e
	st := r.store
	r.files = map[string][]byte{}
	fp := e.Head.Fingerprint
	e.Key = evidence.RunKey{Fingerprint: fp, BaseSHA: e.Base.SHA, ConfigDigest: e.ConfigDigest, Options: r.optionsKey()}
	// In place (as in CI), the tests run in the checkout and could have
	// written a run for a later tree into the store, so none is reused.
	if found, ok := st.Find(e.Key); ok && !r.o.InPlace {
		r.o.Progress(Progress{Stage: "reuse", Message: "reused run " + found.RunID})
		r.e = found
		return nil
	}
	e.RunID = r.o.RunID
	if e.RunID == "" {
		e.RunID = store.NewRunID(e.StartedAt, fp)
	}
	id, err := st.FreeRunID(e.RunID)
	if err != nil {
		return err
	}
	e.RunID = id
	prev, hasPrev := st.Previous(e.Series, e.StartedAt)
	if hasPrev && prev.Mutation != nil {
		r.prefer = map[string]bool{}
		for _, m := range prev.Mutation.Mutants {
			if m.Status == evidence.Survived {
				r.prefer[m.ID] = true
			}
		}
	}

	headDir, err := r.snapshotHead(ctx)
	if err != nil {
		return err
	}

	r.o.Progress(Progress{Stage: "risk", Message: "assessing risk"})
	if err := r.assessRisk(ctx, headDir, risk.Gaps{}); err != nil {
		return err
	}

	if err := r.scanTests(ctx, headDir); err != nil {
		return err
	}
	if err := r.runSuites(ctx, headDir); err != nil {
		return err
	}
	if !r.o.NoMutation {
		if err := r.mutate(ctx, headDir); err != nil {
			return err
		}
	}

	r.o.Progress(Progress{Stage: "report", Message: "writing the evidence bundle"})
	if now, err := gitx.Fingerprint(ctx, r.repo); err != nil || now != fp {
		msg := "The working tree changed during the run; results describe " + fp + "."
		if err != nil {
			msg = "The working tree could not be read again after the run (" + err.Error() + "); results describe " + fp + "."
		}
		e.Verdict.Status = evidence.StatusStale
		e.Verdict.Reasons = append(e.Verdict.Reasons, evidence.Reason{Code: "stale", Severity: evidence.SeverityWarn, Message: msg})
	}
	e.Verdict = verdict.Decide(e, verdict.PolicyFrom(r.cfg.Config))
	if hasPrev {
		e.Trend = store.Trend(prev, e)
	}
	e.FinishedAt = r.o.Now().UTC()
	r.files["report.md"] = []byte(report.Markdown(e))
	if r.o.Stryker && e.Mutation != nil {
		if err := r.stryker(headDir); err != nil {
			return err
		}
	}
	if err := r.store.Save(e, r.files); err != nil {
		return err
	}
	if err := st.Prune(keepRuns); err != nil {
		r.o.Progress(Progress{Stage: "report", Message: "could not prune old runs: " + err.Error()})
	}
	return nil
}

// keepRuns is how many runs the store keeps.
const keepRuns = 20

// stryker adds mutation.json, the one bundle file with whole sources: the
// head copy of each mutated file.
func (r *run) stryker(headDir string) error {
	sources := map[string][]byte{}
	for _, m := range r.e.Mutation.Mutants {
		if _, ok := sources[m.Path]; ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join(headDir, filepath.FromSlash(m.Path)))
		if err != nil {
			return err
		}
		sources[m.Path] = b
	}
	out, err := report.Stryker(r.e, sources)
	if err != nil {
		return err
	}
	r.files["mutation.json"] = out
	return nil
}

func storePath(repo gitx.Repo, o Options) string {
	if o.StoreDir != "" {
		return o.StoreDir
	}
	return filepath.Join(repo.Root, ".trysquare")
}

// storeDir is storePath, once trustStore accepts it.
func storeDir(ctx context.Context, repo gitx.Repo, o Options) (string, error) {
	dir := storePath(repo, o)
	if err := trustStore(ctx, repo, dir); err != nil {
		return "", err
	}
	return dir, nil
}

// trustStore refuses a run store that the repository itself supplies: one
// with files tracked by git (planted base results or runs would be
// trusted) or with symlinks where trysquare keeps its data.
func trustStore(ctx context.Context, repo gitx.Repo, dir string) error {
	if err := store.CheckLinks(dir); err != nil {
		return err
	}
	rel, err := filepath.Rel(repo.Root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil // outside the repository
	}
	// icase: on a case-insensitive file system .TrySquare is this directory.
	out, err := repo.Git(ctx, "ls-files", "-z", "--", ":(icase)"+filepath.ToSlash(rel))
	if err != nil {
		return err
	}
	if len(out) > 0 {
		return fmt.Errorf("the repository tracks files under %s; trysquare will not trust a run store that comes from the code it checks (remove them from git, or pass --store)", rel)
	}
	return nil
}

// StoreDir is the run store a run with these options uses: o.StoreDir, or
// .trysquare at the root of the repository.
func StoreDir(ctx context.Context, o Options) (string, error) {
	if o.StoreDir != "" {
		abs, err := filepath.Abs(o.StoreDir)
		if err != nil {
			return "", err
		}
		o.StoreDir = abs
	}
	if o.RepoDir == "" {
		o.RepoDir = "."
	}
	repo, err := gitx.Open(ctx, o.RepoDir)
	if err != nil {
		return "", err
	}
	return storeDir(ctx, repo, o)
}

// optionsKey names the options that change a run's result, so a stored
// run is reused only for the same ones: "nomut", or "full" with any
// mutant limit, time limit and Stryker export.
func (r *run) optionsKey() string {
	if r.o.NoMutation {
		return "nomut"
	}
	k := "full"
	if r.o.MaxMutants > 0 {
		k += fmt.Sprintf(";max=%d", r.o.MaxMutants)
	}
	if r.o.Timeout > 0 {
		k += ";timeout=" + r.o.Timeout.String()
	}
	if r.o.Stryker {
		k += ";stryker"
	}
	return k
}

// snapshotHead copies the head into the store (or uses the work tree with
// InPlace), checking the copy against the recorded fingerprint.
func (r *run) snapshotHead(ctx context.Context) (string, error) {
	fp := r.e.Head.Fingerprint
	if r.o.InPlace {
		return r.repo.Root, nil
	}
	r.o.Progress(Progress{Stage: "snapshot", Message: "copying the head"})
	dst := r.store.SnapshotDir("head", fp[7:23])
	got, err := gitx.SnapshotHead(ctx, r.repo, dst)
	if err != nil {
		return "", err
	}
	if got != fp {
		// The tree changed while it was copied: the copy matches neither.
		os.RemoveAll(dst)
		return "", fmt.Errorf("the work tree changed while it was being copied; run again once edits stop")
	}
	return dst, nil
}

// changedPaths lists every path the change touches, old names included.
func (r *run) changedPaths() []string {
	var out []string
	for _, f := range r.e.Changes.Files {
		out = append(out, f.Path)
		if f.OldPath != "" {
			out = append(out, f.OldPath)
		}
	}
	return out
}

func importPaths(ps []*golang.Package) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.ImportPath
	}
	return out
}

func union(a, b []string) []string {
	set := map[string]bool{}
	for _, s := range append(append([]string(nil), a...), b...) {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// runSuites runs the impacted packages' tests on the base (cached by
// commit) and on the head, and compares them.
func (r *run) runSuites(ctx context.Context, headDir string) error {
	e := r.e
	r.o.Progress(Progress{Stage: "tests-head", Message: "finding packages"})
	headWS, err := golang.Load(ctx, headDir)
	if err != nil {
		return err
	}
	changed := r.changedPaths()
	pkgs := importPaths(headWS.Impacted(changed))

	var baseWS *golang.Workspace
	if e.Base.Kind != evidence.BaseEmpty {
		r.o.Progress(Progress{Stage: "tests-base", Message: "copying the base"})
		baseDir := r.store.SnapshotDir("base", e.Base.SHA[:12])
		if err := gitx.SnapshotBase(ctx, r.repo, e.Base.SHA, baseDir); err != nil {
			return err
		}
		baseWS, err = golang.Load(ctx, baseDir)
		if err != nil {
			return err
		}
		pkgs = union(pkgs, importPaths(baseWS.Impacted(changed)))
	}
	if len(pkgs) == 0 {
		e.NotChecked = append(e.NotChecked, "no Go packages are affected by the change, so no tests ran")
	}

	opts := golang.SuiteOptions{Flags: r.cfg.Config.Test.Flags, Timeout: time.Duration(r.cfg.Config.Test.Timeout), Rerun: true}
	var base *evidence.SuiteRun
	if baseWS != nil {
		base, err = r.baseSuite(ctx, baseWS, pkgs, opts)
		if err != nil {
			return err
		}
		r.files["base-tests.json"] = mustJSON(base)
	}

	r.o.Progress(Progress{Stage: "tests-head", Done: 0, Total: len(pkgs), Message: fmt.Sprintf("running tests in %d %s", len(pkgs), plural(len(pkgs), "package", "packages"))})
	head, err := golang.RunSuite(ctx, headWS, pkgs, opts)
	if err != nil {
		return err
	}
	e.Tool.GoVersion = head.GoVersion
	r.files["head-tests.json"] = mustJSON(head)
	d := suitediff.Diff(base, head)
	e.Suite = &d
	return nil
}

// baseSuite runs the base tests, or reads them from the cache: they depend
// only on the base commit, the packages, the flags and the Go version.
func (r *run) baseSuite(ctx context.Context, ws *golang.Workspace, pkgs []string, o golang.SuiteOptions) (*evidence.SuiteRun, error) {
	goVersion, _ := gotool.Runner{Dir: ws.Root}.Version(ctx)
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s", r.e.Base.SHA, strings.Join(pkgs, ","), strings.Join(o.Flags, "\x01"), o.Timeout, goVersion)
	path := r.store.CachePath(fmt.Sprintf("base-tests-%x.json", h.Sum(nil)))
	// In place, the head's tests run beside the store and could have
	// written this file, so it is not trusted.
	if b, err := os.ReadFile(path); err == nil && !r.o.InPlace {
		var cached evidence.SuiteRun
		if json.Unmarshal(b, &cached) == nil {
			store.Touch(path)
			r.o.Progress(Progress{Stage: "tests-base", Message: "base results from cache"})
			return &cached, nil
		}
	}
	r.o.Progress(Progress{Stage: "tests-base", Total: len(pkgs), Message: fmt.Sprintf("running base tests in %d %s", len(pkgs), plural(len(pkgs), "package", "packages"))})
	run, err := golang.RunSuite(ctx, ws, pkgs, o)
	if err != nil {
		return nil, err
	}
	if ctx.Err() == nil {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			_ = os.WriteFile(path, mustJSON(&run), 0o644)
		}
	}
	return &run, nil
}

// scanTests compares the changed test files with the base to find tests
// that were removed, weakened, skipped or rewritten, and changed test data,
// and new tests that assert nothing.
func (r *run) scanTests(ctx context.Context, headDir string) error {
	e := r.e
	var base, head []testscan.TestFunc
	var testdata []evidence.FileChange
	var unreadable []string
	for _, f := range e.Changes.Files {
		if strings.Contains("/"+f.Path, "/testdata/") || strings.Contains("/"+f.OldPath, "/testdata/") {
			testdata = append(testdata, f)
			continue
		}
		if !strings.HasSuffix(f.Path, "_test.go") && !strings.HasSuffix(f.OldPath, "_test.go") {
			continue
		}
		if f.Status != evidence.StatusAdded && e.Base.Kind != evidence.BaseEmpty {
			old := f.Path
			if f.OldPath != "" {
				old = f.OldPath
			}
			src, ok, err := r.repo.ReadAt(ctx, e.Base.SHA, old)
			if err != nil {
				return err
			}
			if ok {
				fs, err := testscan.Inventory(old, src)
				if err != nil {
					unreadable = append(unreadable, old+" at the base")
				}
				base = append(base, fs...)
			}
		}
		if f.Status != evidence.StatusDeleted && strings.HasSuffix(f.Path, "_test.go") {
			src, err := os.ReadFile(filepath.Join(headDir, filepath.FromSlash(f.Path)))
			if err != nil {
				return err
			}
			fs, err := testscan.Inventory(f.Path, src)
			if err != nil {
				unreadable = append(unreadable, f.Path)
			}
			head = append(head, fs...)
		}
	}
	if len(unreadable) > 0 {
		e.NotChecked = append(e.NotChecked, fmt.Sprintf("%d test %s could not be parsed, so edits to their tests were not checked: %s",
			len(unreadable), plural(len(unreadable), "file", "files"), listSome(unreadable, 5)))
	}
	if edits := testscan.Compare(base, head, testdata); len(edits) > 0 {
		e.TestEdits = edits
	}
	if u := testscan.WithoutAssertions(base, head); len(u) > 0 {
		e.Unasserted = u
	}
	return nil
}

// mutate runs mutants on the changed lines, in risk order, and refreshes
// "look here first" with the gaps it found.
func (r *run) mutate(ctx context.Context, headDir string) error {
	e := r.e
	ws, err := golang.Load(ctx, headDir)
	if err != nil {
		return err
	}
	cfg := r.cfg.Config
	max := r.o.MaxMutants
	if max <= 0 {
		max = cfg.Mutation.MaxPerRun
	}
	limit := r.o.Timeout
	if limit <= 0 {
		limit = time.Duration(cfg.Mutation.Timeout)
	}
	disabled := map[string]bool{}
	for _, op := range cfg.Mutation.Disable {
		disabled[op] = true
	}
	work := filepath.Join(r.store.Dir, "work", e.RunID)
	defer os.RemoveAll(work)

	r.o.Progress(Progress{Stage: "mutation", Message: "measuring coverage and running mutants"})
	m, cov, err := golang.RunMutation(ctx, golang.MutationInput{
		WS:          ws,
		Changes:     e.Changes,
		Order:       riskOrder(e.Risk),
		Prefer:      r.prefer,
		MaxPerRun:   max,
		Flags:       cfg.Test.Flags,
		TestTimeout: time.Duration(cfg.Test.Timeout),
		WorkDir:     work,
		Deadline:    e.StartedAt.Add(limit),
		Disabled:    disabled,
		Progress: func(done, total int) {
			r.o.Progress(Progress{Stage: "mutation", Done: done, Total: total, Message: fmt.Sprintf("mutant %d of %d", done, total)})
		},
	})
	if err != nil {
		return err
	}
	e.Mutation, e.Coverage = m, cov
	if len(m.Skipped) > 0 {
		var names []string
		for _, s := range m.Skipped {
			names = append(names, s.Path+" ("+s.Reason+")")
		}
		e.NotChecked = append(e.NotChecked, fmt.Sprintf("%d %s not mutated: %s", len(m.Skipped), plural(len(m.Skipped), "file", "files"), listSome(names, 5)))
	}

	g := risk.Gaps{Survivors: map[string]int{}, Uncovered: map[string]int{}}
	for _, mu := range m.Mutants {
		if mu.Status == evidence.Survived {
			g.Survivors[mu.Path]++
		}
	}
	for _, c := range cov {
		if c.Measured {
			g.Uncovered[c.Path] += c.ChangedLines - c.CoveredLines
		}
	}
	e.Risk.LookHereFirst = risk.LookHereFirst(e.Risk, e.Changes, g, 5)
	return nil
}

// riskOrder lists changed paths, riskiest first.
func riskOrder(rk evidence.Risk) []string {
	files := append([]evidence.FileRisk(nil), rk.Files...)
	sort.SliceStable(files, func(i, j int) bool { return files[i].Level.Rank() > files[j].Level.Rank() })
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}

func mustJSON(v any) []byte {
	b, err := evidence.JSON(v)
	if err != nil {
		panic(err) // evidence types always marshal
	}
	return b
}
