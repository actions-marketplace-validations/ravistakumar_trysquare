package report

import (
	"fmt"
	"time"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/verdict"
)

var t0 = time.Date(2026, 12, 5, 18, 12, 3, 0, time.UTC)

func rg(s, e int) evidence.LineRange { return evidence.LineRange{Start: s, End: e} }

func survivor(id, path string, line int, snippet, orig, repl string) evidence.Mutant {
	col := 1
	for i := 0; i+len(orig) <= len(snippet); i++ {
		if snippet[i:i+len(orig)] == orig {
			col = i + 1
			break
		}
	}
	return evidence.Mutant{
		ID: id, Path: path, Package: "example.com/shop/" + pathDir(path), Operator: "comparison",
		Original: orig, Replacement: repl, Line: line, Col: col, EndLine: line, EndCol: col + len(orig),
		Status: evidence.Survived, TestsRun: 14, Snippet: snippet,
		Hint: "No test tells < from <= here. Add a case where expiry equals now.",
	}
}

func pathDir(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return "."
}

func decide(e *evidence.Evidence) *evidence.Evidence {
	e.Verdict = verdict.Decide(e, verdict.Policy{})
	return e
}

func warnFull() *evidence.Evidence {
	e := &evidence.Evidence{
		Schema: evidence.Schema, RunID: "run_20261205T181203Z_9b7e", Series: "feature/session",
		Key:       evidence.RunKey{Fingerprint: "sha256:1111111111111111111111111111111111111111111111111111111111111111", Options: "full"},
		StartedAt: t0, FinishedAt: t0.Add(108 * time.Second),
		Base: evidence.Base{Kind: evidence.BaseRemoteDefault, Ref: "origin/main", SHA: "3f2a1c9d0000000000000000000000000000beef"},
		Head: evidence.Head{Commit: "9b7e4d2a0000000000000000000000000000cafe", Fingerprint: "sha256:1111"},
		Changes: evidence.ChangeSet{AddedLines: 142, DeletedLines: 37, Files: []evidence.FileChange{
			{Path: "auth/session.go", Status: evidence.StatusModified, Added: []evidence.LineRange{rg(41, 58)}, AddedLines: 31, DeletedLines: 10},
			{Path: "auth/session_test.go", Status: evidence.StatusModified, AddedLines: 60, DeletedLines: 12},
			{Path: "store/wal.go", Status: evidence.StatusModified, Added: []evidence.LineRange{rg(120, 131)}, AddedLines: 12, DeletedLines: 5},
			{Path: "go.sum", Status: evidence.StatusModified, AddedLines: 2, DeletedLines: 2},
			{Path: "docs/logo.png", Status: evidence.StatusAdded, Binary: true},
			{Path: "README.md", Status: evidence.StatusModified, AddedLines: 37, DeletedLines: 8},
		}},
		Risk: evidence.Risk{
			Level: evidence.LevelHigh,
			Files: []evidence.FileRisk{{Path: "auth/session.go", Level: evidence.LevelHigh}, {Path: "store/wal.go", Level: evidence.LevelHigh}},
			Findings: []evidence.Finding{
				{Kind: "security-sensitive", Level: evidence.LevelHigh, Path: "auth/session.go", Reason: "security-sensitive path"},
				{Kind: "error-check-removed", Level: evidence.LevelHigh, Path: "store/wal.go", Lines: []evidence.LineRange{rg(124, 124)}, Reason: "error check removed"},
				{Kind: "dependency-manifest", Level: evidence.LevelMedium, Path: "go.sum", Reason: "dependency manifest changed"},
			},
			LookHereFirst: []evidence.Focus{
				{Path: "auth/session.go", Lines: rg(41, 58), Reasons: []string{"security-sensitive", "2 surviving mutants"}},
				{Path: "store/wal.go", Lines: rg(120, 131), Reasons: []string{"error check removed", "2 changed lines not covered by any test"}},
			},
		},
		Suite: &evidence.SuiteDiff{
			BaseAvailable: true,
			Added:         []evidence.TestRef{{Package: "example.com/shop/auth", Test: "TestExpiry"}, {Package: "example.com/shop/auth", Test: "TestRenew"}, {Package: "example.com/shop/store", Test: "TestWALReplay"}, {Package: "example.com/shop/store", Test: "TestWALTruncate"}},
			Removed:       []evidence.TestRef{},
			NewlyFailing:  []evidence.TestRef{}, Fixed: []evidence.TestRef{}, StillFailing: []evidence.TestRef{},
			NewlySkipped: []evidence.TestRef{{Package: "example.com/shop/store", Test: "TestWALFsync"}},
			Flaky:        []evidence.TestRef{},
			BuildBroken:  []string{}, PackageFailures: []string{},
			HeadTests: 40, HeadPassing: 39,
		},
		TestEdits: []evidence.TestEdit{{Path: "auth/session_test.go", Test: "TestRefund", Kind: evidence.EditAssertionsReduced, Line: 88, AssertionsBefore: 5, AssertionsAfter: 3}},
		Coverage: []evidence.FileCoverage{
			{Path: "auth/session.go", ChangedLines: 31, CoveredLines: 31, Measured: true},
			{Path: "store/wal.go", ChangedLines: 12, CoveredLines: 10, Uncovered: []evidence.LineRange{rg(124, 125)}, Measured: true},
		},
		Mutation: &evidence.Mutation{
			Complete: true, MaxPerRun: 40,
			Mutants: []evidence.Mutant{
				survivor("m_4f2a9c", "auth/session.go", 47, "\tif expiry < now {", "<", "<="),
				survivor("m_77aa01", "auth/session.go", 52, "\treturn renewed && valid", "&&", "||"),
				{ID: "m_n1", Path: "store/wal.go", Line: 140, Status: evidence.NotRun, Reason: "over the limit of 40 mutants per run"},
				{ID: "m_n2", Path: "store/wal.go", Line: 141, Status: evidence.NotRun, Reason: "over the limit of 40 mutants per run"},
				{ID: "m_n3", Path: "store/wal.go", Line: 142, Status: evidence.NotRun, Reason: "over the limit of 40 mutants per run"},
			},
			Counts:  map[evidence.MutantStatus]int{evidence.Killed: 19, evidence.Survived: 2, evidence.NoCoverage: 1, evidence.NotRun: 3},
			Skipped: []evidence.SkippedFile{{Path: "store/wal_linux.go", Reason: "excluded by build constraints on this platform"}},
		},
		Trend: &evidence.Trend{
			PreviousRunID:   "run_20261205T175901Z_1c3d",
			Survivors:       evidence.SurvivorTrend{Fixed: []string{"m_a", "m_b", "m_c"}, Persisted: []string{"m_4f2a9c", "m_77aa01"}, New: []string{}},
			SurvivorsBefore: 5, SurvivorsAfter: 2, RiskBefore: evidence.LevelHigh, RiskAfter: evidence.LevelHigh,
		},
		NotChecked: []string{"1 binary file: docs/logo.png", "1 file not mutated: store/wal_linux.go (excluded by build constraints on this platform)"},
	}
	for i := 0; i < 19; i++ {
		e.Mutation.Mutants = append(e.Mutation.Mutants, evidence.Mutant{ID: fmt.Sprintf("m_k%02d", i), Path: "auth/session.go", Line: 41 + i%17, Status: evidence.Killed, TestsRun: 14})
	}
	return decide(e)
}

func failRegression() *evidence.Evidence {
	e := &evidence.Evidence{
		Schema: evidence.Schema, RunID: "run_20261205T190000Z_aaaa", Series: "main",
		StartedAt: t0, FinishedAt: t0.Add(41 * time.Second),
		Base: evidence.Base{Kind: evidence.BaseFlag, Ref: "v1.2.0", SHA: "aaaaaaa000000000000000000000000000000000"},
		Head: evidence.Head{Commit: "bbbbbbb000000000000000000000000000000000", Dirty: true, Fingerprint: "sha256:2222"},
		Changes: evidence.ChangeSet{AddedLines: 3, DeletedLines: 3, Files: []evidence.FileChange{
			{Path: "calc/calc.go", Status: evidence.StatusModified, Added: []evidence.LineRange{rg(10, 12)}, AddedLines: 3, DeletedLines: 3},
		}},
		Risk: evidence.Risk{Level: evidence.LevelLow, Files: []evidence.FileRisk{{Path: "calc/calc.go", Level: evidence.LevelLow}}, Findings: []evidence.Finding{}, LookHereFirst: []evidence.Focus{}},
		Suite: &evidence.SuiteDiff{
			BaseAvailable: true,
			Added:         []evidence.TestRef{}, Removed: []evidence.TestRef{}, Fixed: []evidence.TestRef{}, StillFailing: []evidence.TestRef{},
			NewlyFailing: []evidence.TestRef{{Package: "example.com/calc", Test: "TestAdd"}},
			NewlySkipped: []evidence.TestRef{}, Flaky: []evidence.TestRef{},
			BuildBroken: []string{"example.com/calc/cmd"}, PackageFailures: []string{},
			HeadTests: 3, HeadPassing: 2,
		},
	}
	return decide(e)
}

func noBasePass() *evidence.Evidence {
	e := &evidence.Evidence{
		Schema: evidence.Schema, RunID: "run_20261205T200000Z_cccc", Series: "main",
		StartedAt: t0, FinishedAt: t0.Add(9 * time.Second),
		Base: evidence.Base{Kind: evidence.BaseEmpty, SHA: "4b825dc642cb6eb9a060e54bf8d69288fbee4904"},
		Head: evidence.Head{Dirty: true, Fingerprint: "sha256:3333"},
		Changes: evidence.ChangeSet{AddedLines: 20, Files: []evidence.FileChange{
			{Path: "main.go", Status: evidence.StatusAdded, Added: []evidence.LineRange{rg(1, 20)}, AddedLines: 20},
		}},
		Risk: evidence.Risk{Level: evidence.LevelLow, Files: []evidence.FileRisk{{Path: "main.go", Level: evidence.LevelLow}}, Findings: []evidence.Finding{}, LookHereFirst: []evidence.Focus{}},
		Suite: &evidence.SuiteDiff{
			Added:   []evidence.TestRef{{Package: "example.com/m", Test: "TestMain"}},
			Removed: []evidence.TestRef{}, Fixed: []evidence.TestRef{}, StillFailing: []evidence.TestRef{},
			NewlyFailing: []evidence.TestRef{}, NewlySkipped: []evidence.TestRef{}, Flaky: []evidence.TestRef{},
			BuildBroken: []string{}, PackageFailures: []string{},
			HeadTests: 1, HeadPassing: 1,
		},
		Coverage: []evidence.FileCoverage{{Path: "main.go", ChangedLines: 12, CoveredLines: 12, Measured: true}},
		Mutation: &evidence.Mutation{Complete: true, MaxPerRun: 40, Counts: map[evidence.MutantStatus]int{evidence.Killed: 4},
			Mutants: []evidence.Mutant{{ID: "m_1", Path: "main.go", Line: 3, Status: evidence.Killed}, {ID: "m_2", Path: "main.go", Line: 5, Status: evidence.Killed}, {ID: "m_3", Path: "main.go", Line: 7, Status: evidence.Killed}, {ID: "m_4", Path: "main.go", Line: 9, Status: evidence.Killed}}},
	}
	return decide(e)
}
