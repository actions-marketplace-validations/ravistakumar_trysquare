// Package risk says where a change is risky and where a reviewer should look
// first.
//
// Risk here is a property of what changed, not a prediction: a migration, a
// CI workflow or a file under an auth directory deserves a closer look no
// matter how well it is tested. Levels are plain and deterministic so the same
// change always gets the same answer; the ranking then puts risky places with
// weak verification first.
package risk

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

// PathRule flags files by path. A file matches if any pattern matches it, or
// if any of its path segments (lower-cased, extension removed) is one of
// Segments.
type PathRule struct {
	Kind     string
	Patterns []string
	Segments []string
	Level    evidence.Level
	Reason   string
}

func (r PathRule) matches(p string) bool {
	for _, pat := range r.Patterns {
		if Match(pat, p) {
			return true
		}
	}
	if len(r.Segments) > 0 {
		for _, seg := range strings.Split(p, "/") {
			seg = strings.ToLower(strings.TrimSuffix(seg, path.Ext(seg)))
			for _, s := range r.Segments {
				if seg == s {
					return true
				}
			}
		}
	}
	return false
}

// DefaultRules are the built-in path rules.
var DefaultRules = []PathRule{
	{Kind: "dependency-manifest", Level: evidence.LevelMedium, Reason: "dependency change: new code runs in your build",
		Patterns: []string{"go.mod", "go.sum", "package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "requirements*.txt", "pyproject.toml", "poetry.lock", "Cargo.toml", "Cargo.lock", "Gemfile", "Gemfile.lock"}},
	{Kind: "ci-config", Level: evidence.LevelHigh, Reason: "changes what CI runs and with which permissions",
		Patterns: []string{".github/workflows/**", ".gitlab-ci.yml", ".circleci/**", "Jenkinsfile", "azure-pipelines.yml"}},
	{Kind: "build-config", Level: evidence.LevelMedium, Reason: "changes how the software is built or shipped",
		Patterns: []string{"Makefile", "Dockerfile", "Dockerfile.*", ".goreleaser.yml", ".goreleaser.yaml"}},
	{Kind: "migration", Level: evidence.LevelHigh, Reason: "data migration: often irreversible",
		Patterns: []string{"**/migrations/**", "**/migrate/**", "*.sql"}},
	{Kind: "infra", Level: evidence.LevelHigh, Reason: "infrastructure change",
		Patterns: []string{"*.tf", "*.tfvars", "**/k8s/**", "**/helm/**", "**/charts/**", "kustomization.yaml"}},
	{Kind: "security-sensitive", Level: evidence.LevelHigh, Reason: "security-sensitive area",
		Segments: []string{"auth", "authn", "authz", "crypto", "secret", "secrets", "session", "sessions", "token", "tokens", "password", "passwords", "permission", "permissions", "acl", "oauth", "jwt", "tls", "cert", "certs"}},
	{Kind: "verification-config", Level: evidence.LevelHigh, Reason: "changes the verification rules; ignored for this run",
		Patterns: []string{"trysquare.yaml"}},
	{Kind: "generated", Level: evidence.LevelLow, Reason: "generated: review the generator input instead",
		Patterns: []string{"*.pb.go", "*_gen.go", "zz_generated*.go"}},
	{Kind: "docs", Level: evidence.LevelLow, Reason: "documentation",
		Patterns: []string{"*.md", "docs/**"}},
	{Kind: "tests", Level: evidence.LevelLow, Reason: "test code",
		Patterns: []string{"*_test.go", "**/testdata/**"}},
}

// AssessPaths returns one finding per file and matching rule kind.
func AssessPaths(cs evidence.ChangeSet, rules []PathRule) []evidence.Finding {
	var out []evidence.Finding
	for _, f := range cs.Files {
		seen := make(map[string]bool)
		for _, r := range rules {
			if seen[r.Kind] || !r.matches(f.Path) {
				continue
			}
			seen[r.Kind] = true
			out = append(out, evidence.Finding{Kind: r.Kind, Level: r.Level, Path: f.Path, Reason: r.Reason})
		}
	}
	SortFindings(out)
	return out
}

// SortFindings orders findings by path, then level (highest first), then kind.
func SortFindings(fs []evidence.Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].Path != fs[j].Path {
			return fs[i].Path < fs[j].Path
		}
		if fs[i].Level.Rank() != fs[j].Level.Rank() {
			return fs[i].Level.Rank() > fs[j].Level.Rank()
		}
		return fs[i].Kind < fs[j].Kind
	})
}

// Summarize sets a level for every changed file and for the change.
// A file's level is its highest finding, raised one step when it has two or
// more different kinds of finding at high; files without findings are low.
func Summarize(cs evidence.ChangeSet, findings []evidence.Finding) evidence.Risk {
	r := evidence.Risk{Level: evidence.LevelLow, Findings: findings, Files: []evidence.FileRisk{}, LookHereFirst: []evidence.Focus{}}
	if r.Findings == nil {
		r.Findings = []evidence.Finding{}
	}
	for _, f := range cs.Files {
		level := evidence.LevelLow
		highKinds := make(map[string]bool)
		for _, fd := range findings {
			if fd.Path != f.Path {
				continue
			}
			level = evidence.MaxLevel(level, fd.Level)
			if fd.Level.Rank() >= evidence.LevelHigh.Rank() {
				highKinds[fd.Kind] = true
			}
		}
		if len(highKinds) >= 2 {
			level = level.Raise()
		}
		r.Files = append(r.Files, evidence.FileRisk{Path: f.Path, Level: level})
		r.Level = evidence.MaxLevel(r.Level, level)
	}
	return r
}

// Gaps are per-file verification gaps found by later stages.
type Gaps struct {
	Survivors map[string]int // surviving mutants
	Uncovered map[string]int // changed lines no test executed
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// LookHereFirst ranks files that are at least medium risk or have a
// verification gap: by level, then by gaps, then by size of change, then by
// path. It returns at most n entries.
func LookHereFirst(r evidence.Risk, cs evidence.ChangeSet, g Gaps, n int) []evidence.Focus {
	type cand struct {
		focus   evidence.Focus
		level   evidence.Level
		gaps    int
		changed int
	}
	var cands []cand
	for _, f := range cs.Files {
		level := evidence.LevelLow
		for _, fr := range r.Files {
			if fr.Path == f.Path {
				level = fr.Level
			}
		}
		surv, unc := g.Survivors[f.Path], g.Uncovered[f.Path]
		if level.Rank() < evidence.LevelMedium.Rank() && surv == 0 && unc == 0 {
			continue
		}
		c := cand{level: level, gaps: surv + unc, changed: f.AddedLines + f.DeletedLines}
		c.focus.Path = f.Path
		if len(f.Added) > 0 {
			c.focus.Lines = evidence.LineRange{Start: f.Added[0].Start, End: f.Added[len(f.Added)-1].End}
		}
		seen := make(map[string]bool)
		for _, fd := range r.Findings {
			if fd.Path == f.Path && fd.Level.Rank() >= evidence.LevelMedium.Rank() && !seen[fd.Reason] {
				seen[fd.Reason] = true
				c.focus.Reasons = append(c.focus.Reasons, fd.Reason)
			}
		}
		if surv > 0 {
			c.focus.Reasons = append(c.focus.Reasons, plural(surv, "surviving mutant", "surviving mutants"))
		}
		if unc > 0 {
			c.focus.Reasons = append(c.focus.Reasons, plural(unc, "changed line not covered by any test", "changed lines not covered by any test"))
		}
		cands = append(cands, c)
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.level.Rank() != b.level.Rank() {
			return a.level.Rank() > b.level.Rank()
		}
		if a.gaps != b.gaps {
			return a.gaps > b.gaps
		}
		if a.changed != b.changed {
			return a.changed > b.changed
		}
		return a.focus.Path < b.focus.Path
	})
	out := []evidence.Focus{}
	for i := 0; i < len(cands) && i < n; i++ {
		out = append(out, cands[i].focus)
	}
	return out
}
