// Package pipeline runs a verification from start to finish: base, change
// set, risk, tests, mutation, verdict and evidence bundle.
//
// Each stage is a function of the evidence gathered so far; this package
// only orders them, reports progress and decides what is written to disk.
package pipeline

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/ravistakumar/trysquare/internal/config"
	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/gitx"
	"github.com/ravistakumar/trysquare/internal/golang"
	"github.com/ravistakumar/trysquare/internal/risk"
	"github.com/ravistakumar/trysquare/internal/store"
	"github.com/ravistakumar/trysquare/internal/version"
)

// Progress reports where a run is.
type Progress struct {
	Stage   string `json:"stage"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Message string `json:"message,omitempty"`
}

// Options control a run.
type Options struct {
	RepoDir    string // any directory inside the work tree; default "."
	Base       string // ref or SHA; default: see gitx.ResolveBase
	StoreDir   string // default <repo>/.trysquare
	RunID      string // default: generated
	Series     string // default: the branch name
	InPlace    bool   // run tests in the work tree instead of a snapshot
	NoMutation bool
	RiskOnly   bool // no tests, nothing written
	Stryker    bool // also write mutation.json in the Stryker format
	MaxMutants int  // 0 means the config's value
	Timeout    time.Duration
	Now        func() time.Time
	Progress   func(Progress)
}

func (o *Options) defaults() {
	if o.RepoDir == "" {
		o.RepoDir = "."
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Progress == nil {
		o.Progress = func(Progress) {}
	}
}

// run holds the state shared by the stages of one run.
type run struct {
	o      Options
	repo   gitx.Repo
	cfg    config.Loaded
	e      *evidence.Evidence
	store  *store.Store
	files  map[string][]byte // bundle files besides evidence.json
	prefer map[string]bool   // mutant IDs that survived the previous run
}

// Run verifies the change in o.RepoDir.
func Run(ctx context.Context, o Options) (*evidence.Evidence, error) {
	o.defaults()
	repo, err := gitx.Open(ctx, o.RepoDir)
	if err != nil {
		return nil, err
	}
	// Tests run with the snapshot as their working directory, so a relative
	// store (--store ../runs) must be fixed to where trysquare started.
	if o.StoreDir != "" {
		if o.StoreDir, err = filepath.Abs(o.StoreDir); err != nil {
			return nil, err
		}
	}
	r := &run{o: o, repo: repo, e: &evidence.Evidence{Schema: evidence.Schema, StartedAt: o.Now().UTC()}}
	if o.RiskOnly {
		if err := r.prepare(ctx); err != nil {
			return nil, err
		}
	} else {
		// The store is opened (so it ignores itself) and locked before the
		// change set is read, and the tree must not change while it is read:
		// a run that waited for the lock must not describe an older tree.
		dir, err := storeDir(ctx, repo, o)
		if err != nil {
			return nil, err
		}
		st, err := store.Open(dir)
		if err != nil {
			return nil, err
		}
		r.store = st
		unlock, err := st.Lock(ctx)
		if err != nil {
			return nil, err
		}
		defer unlock()
		if err := r.prepareStable(ctx); err != nil {
			return nil, err
		}
	}
	if o.RiskOnly {
		if err := r.assessRisk(ctx, r.repo.Root, risk.Gaps{}); err != nil {
			return nil, err
		}
		r.e.Verdict = evidence.Verdict{
			Result: evidence.ResultPass,
			Status: evidence.StatusComplete,
			Reasons: []evidence.Reason{{Code: "risk_only", Severity: evidence.SeverityInfo,
				Message: "Risk only: tests and mutation testing were not run."}},
		}
		r.e.FinishedAt = o.Now().UTC()
		return r.e, nil
	}
	if err := r.verify(ctx); err != nil {
		return nil, err
	}
	return r.e, nil
}

// prepareStable runs prepare between two fingerprints of the tree and
// records the fingerprint, retrying while the tree keeps changing.
func (r *run) prepareStable(ctx context.Context) error {
	r.o.Progress(Progress{Stage: "snapshot", Message: "fingerprinting the head"})
	before, err := gitx.Fingerprint(ctx, r.repo)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 3; attempt++ {
		if err := r.prepare(ctx); err != nil {
			return err
		}
		after, err := gitx.Fingerprint(ctx, r.repo)
		if err != nil {
			return err
		}
		if after == before {
			r.e.Head.Fingerprint = after
			return nil
		}
		before = after
	}
	return fmt.Errorf("the work tree kept changing while trysquare read the change; run again once edits stop")
}

// prepare resolves the base, loads the config and computes the change set.
func (r *run) prepare(ctx context.Context) error {
	e := r.e
	e.Series = r.o.Series
	if e.Series == "" {
		e.Series = r.repo.Series(ctx)
	}
	e.Tool = evidence.ToolInfo{Version: version.String(), GitVersion: r.repo.GitVersion(ctx)}

	r.o.Progress(Progress{Stage: "changes", Message: "resolving base"})
	base, err := gitx.ResolveBase(ctx, r.repo, r.o.Base)
	if err != nil {
		return err
	}
	e.Base = base
	if commit, ok, err := r.repo.HeadCommit(ctx); err != nil {
		return err
	} else if ok {
		e.Head.Commit = commit
	}
	status, err := r.repo.Git(ctx, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return err
	}
	e.Head.Dirty = len(strings.TrimSpace(string(status))) > 0

	r.cfg, err = config.Load(ctx, r.repo, base)
	if err != nil {
		return err
	}
	e.ConfigDigest, e.ConfigSource = r.cfg.Digest, r.cfg.Source

	cs, err := gitx.Diff(ctx, r.repo, base)
	if err != nil {
		return err
	}
	e.Changes = r.applyIgnore(dropStore(cs, r.repo, r.o))
	return nil
}

// dropStore removes the run store's own files from a change set, for a
// store inside the repository whose .gitignore is missing (a CI cache
// restores runs/ without it).
func dropStore(cs evidence.ChangeSet, repo gitx.Repo, o Options) evidence.ChangeSet {
	rel, err := filepath.Rel(repo.Root, storePath(repo, o))
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return cs
	}
	prefix := filepath.ToSlash(rel) + "/"
	kept := cs.Files[:0:0]
	out := evidence.ChangeSet{}
	for _, f := range cs.Files {
		if strings.HasPrefix(f.Path, prefix) {
			continue
		}
		kept = append(kept, f)
		out.AddedLines += f.AddedLines
		out.DeletedLines += f.DeletedLines
	}
	if kept == nil {
		kept = []evidence.FileChange{}
	}
	out.Files = kept
	return out
}

// applyIgnore drops files matching the config's ignore patterns and records
// them as not checked.
func (r *run) applyIgnore(cs evidence.ChangeSet) evidence.ChangeSet {
	if len(r.cfg.Config.Ignore) == 0 {
		return cs
	}
	var kept []evidence.FileChange
	var dropped []string
	for _, f := range cs.Files {
		ignored := false
		for _, p := range r.cfg.Config.Ignore {
			if f.Path == config.FileName || f.OldPath == config.FileName {
				break // the rules file itself is always checked
			}
			if risk.Match(p, f.Path) {
				ignored = true
				break
			}
		}
		if ignored {
			dropped = append(dropped, f.Path)
			continue
		}
		kept = append(kept, f)
	}
	out := evidence.ChangeSet{Files: kept}
	if out.Files == nil {
		out.Files = []evidence.FileChange{}
	}
	for _, f := range kept {
		out.AddedLines += f.AddedLines
		out.DeletedLines += f.DeletedLines
	}
	if len(dropped) > 0 {
		r.e.NotChecked = append(r.e.NotChecked, fmt.Sprintf("%d %s excluded by ignore patterns in %s: %s",
			len(dropped), plural(len(dropped), "file", "files"), config.FileName, listSome(dropped, 5)))
	}
	return out
}

// assessRisk fills in the risk section from path rules, Go syntax rules
// (head files read from headDir) and the given gaps.
func (r *run) assessRisk(ctx context.Context, headDir string, g risk.Gaps) error {
	findings := risk.AssessPaths(r.e.Changes, r.cfg.Config.Rules())
	goFindings, err := r.assessGo(ctx, headDir)
	if err != nil {
		return err
	}
	findings = append(findings, goFindings...)
	risk.SortFindings(findings)
	r.e.Risk = risk.Summarize(r.e.Changes, findings)
	r.e.Risk.LookHereFirst = risk.LookHereFirst(r.e.Risk, r.e.Changes, g, 5)
	return nil
}

func goSource(p string) bool {
	return strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") && !strings.Contains("/"+p, "/testdata/")
}

// assessGo applies the Go syntax rules to every changed non-test Go file.
// An exported name that left one file but appears in another changed file
// of the same directory was moved, not removed.
func (r *run) assessGo(ctx context.Context, headDir string) ([]evidence.Finding, error) {
	type pair struct {
		f          evidence.FileChange
		base, head []byte
	}
	var files []pair
	headNames := map[string]map[string]bool{} // directory -> exported names at head
	for _, f := range r.e.Changes.Files {
		if f.Binary || !(goSource(f.Path) || goSource(f.OldPath)) {
			continue
		}
		var p pair
		p.f = f
		if r.e.Base.Kind != evidence.BaseEmpty && f.Status != evidence.StatusAdded {
			old := f.Path
			if f.OldPath != "" {
				old = f.OldPath
			}
			b, ok, err := r.repo.ReadAt(ctx, r.e.Base.SHA, old)
			if err != nil {
				return nil, err
			}
			if ok {
				p.base = b
			}
		}
		if f.Status != evidence.StatusDeleted {
			b, err := os.ReadFile(filepath.Join(headDir, filepath.FromSlash(f.Path)))
			if err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			p.head = b
			dir := path.Dir(f.Path)
			if headNames[dir] == nil {
				headNames[dir] = map[string]bool{}
			}
			for n := range golang.ExportedNames(f.Path, b) {
				headNames[dir][n] = true
			}
		}
		files = append(files, p)
	}
	var out []evidence.Finding
	for _, p := range files {
		for _, fd := range golang.AssessGo(p.f.Path, p.base, p.head, p.f.Added) {
			if fd.Kind == "exported-api-removed" && movedWithin(fd.Reason, headNames[path.Dir(p.f.Path)]) {
				continue
			}
			out = append(out, fd)
		}
	}
	return out, nil
}

// movedWithin reports whether the name in an "exported API removed (Name)"
// reason still exists in the directory.
func movedWithin(reason string, names map[string]bool) bool {
	i, j := strings.LastIndexByte(reason, '('), strings.LastIndexByte(reason, ')')
	return i >= 0 && j > i && names[reason[i+1:j]]
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func listSome(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:n], ", ") + fmt.Sprintf(" and %d more", len(items)-n)
}
