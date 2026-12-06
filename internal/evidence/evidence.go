// Package evidence defines the record trysquare keeps of a verification run.
//
// evidence.json is the source of truth for a run: the reviewer report, the
// MCP answers and the trend against the previous run are all derived from
// it. The types here are shared by every stage, carry no behaviour beyond a
// few helpers, and change only with a new Schema value.
package evidence

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Schema names the version of the evidence.json format.
const Schema = "trysquare.evidence/v1"

// JSON encodes v the way trysquare writes JSON everywhere: indented, with a
// final newline, and without escaping <, > and &, so code in mutants and
// snippets stays readable.
func JSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Level is a risk level: low < medium < high < critical.
type Level string

const (
	LevelLow      Level = "low"
	LevelMedium   Level = "medium"
	LevelHigh     Level = "high"
	LevelCritical Level = "critical"
)

// Rank orders levels: low 1 … critical 4, and 0 for the empty level.
func (l Level) Rank() int {
	switch l {
	case LevelLow:
		return 1
	case LevelMedium:
		return 2
	case LevelHigh:
		return 3
	case LevelCritical:
		return 4
	}
	return 0
}

// Raise returns the next level up, stopping at critical.
func (l Level) Raise() Level {
	switch l {
	case LevelLow:
		return LevelMedium
	case LevelMedium:
		return LevelHigh
	default:
		return LevelCritical
	}
}

// MaxLevel returns the higher of a and b.
func MaxLevel(a, b Level) Level {
	if b.Rank() > a.Rank() {
		return b
	}
	return a
}

// ParseLevel accepts a level name in any case.
func ParseLevel(s string) (Level, error) {
	l := Level(strings.ToLower(strings.TrimSpace(s)))
	if l.Rank() == 0 {
		return "", fmt.Errorf("unknown risk level %q (want low, medium, high or critical)", s)
	}
	return l, nil
}

// LineRange is a run of lines, 1-based and inclusive.
type LineRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Lines expands ranges into sorted, distinct line numbers.
func Lines(rs []LineRange) []int {
	seen := make(map[int]bool)
	var out []int
	for _, r := range rs {
		for l := r.Start; l <= r.End; l++ {
			if !seen[l] {
				seen[l] = true
				out = append(out, l)
			}
		}
	}
	sort.Ints(out)
	return out
}

// Ranges compresses sorted line numbers into ranges.
func Ranges(lines []int) []LineRange {
	var out []LineRange
	for _, l := range lines {
		if n := len(out); n > 0 && out[n-1].End+1 == l {
			out[n-1].End = l
			continue
		}
		out = append(out, LineRange{Start: l, End: l})
	}
	return out
}

// BaseKind says how the base commit was chosen.
type BaseKind string

const (
	BaseFlag          BaseKind = "flag"
	BaseEnv           BaseKind = "env"
	BaseRemoteDefault BaseKind = "remote-default"
	BaseLocalDefault  BaseKind = "local-default"
	BaseHead          BaseKind = "head"
	BaseEmpty         BaseKind = "empty"
)

// Base is the commit the change is compared with.
type Base struct {
	Kind BaseKind `json:"kind"`
	Ref  string   `json:"ref,omitempty"`
	SHA  string   `json:"sha"`
}

// Head is the state that was verified.
type Head struct {
	Commit      string `json:"commit,omitempty"`
	Dirty       bool   `json:"dirty"`
	Fingerprint string `json:"fingerprint"`
}

// FileStatus is how a file changed.
type FileStatus string

const (
	StatusAdded    FileStatus = "added"
	StatusModified FileStatus = "modified"
	StatusDeleted  FileStatus = "deleted"
	StatusRenamed  FileStatus = "renamed"
)

// FileChange is one changed file.
type FileChange struct {
	Path         string      `json:"path"`
	OldPath      string      `json:"old_path,omitempty"`
	Status       FileStatus  `json:"status"`
	Binary       bool        `json:"binary,omitempty"`
	Added        []LineRange `json:"added,omitempty"` // head lines added or changed
	AddedLines   int         `json:"added_lines"`
	DeletedLines int         `json:"deleted_lines"`
}

// ChangeSet is everything that differs between base and head.
type ChangeSet struct {
	Files        []FileChange `json:"files"`
	AddedLines   int          `json:"added_lines"`
	DeletedLines int          `json:"deleted_lines"`
}

// Finding is one reason a change is risky.
type Finding struct {
	Kind   string      `json:"kind"`
	Level  Level       `json:"level"`
	Path   string      `json:"path"`
	Lines  []LineRange `json:"lines,omitempty"`
	Reason string      `json:"reason"`
}

// FileRisk is the risk level of one file.
type FileRisk struct {
	Path  string `json:"path"`
	Level Level  `json:"level"`
}

// Focus is a place a reviewer should look first.
type Focus struct {
	Path    string    `json:"path"`
	Lines   LineRange `json:"lines"`
	Reasons []string  `json:"reasons"`
}

// Risk is the risk assessment of a change.
type Risk struct {
	Level         Level      `json:"level"`
	Files         []FileRisk `json:"files"`
	Findings      []Finding  `json:"findings"`
	LookHereFirst []Focus    `json:"look_here_first"`
}

// TestOutcome is how one top-level test ended.
type TestOutcome string

const (
	TestPass        TestOutcome = "pass"
	TestFail        TestOutcome = "fail"
	TestSkip        TestOutcome = "skip"
	TestInterrupted TestOutcome = "interrupted"
	TestFlaky       TestOutcome = "flaky" // failed, then passed when run again
)

// PackageStatus is how one package's tests ended.
type PackageStatus string

const (
	PackagePass        PackageStatus = "pass"
	PackageFail        PackageStatus = "fail"
	PackageBuildFailed PackageStatus = "build-failed"
	PackageNoTests     PackageStatus = "no-tests"
	PackageMissing     PackageStatus = "missing"
	PackageTimeout     PackageStatus = "timeout"
)

// PackageRun is one package's test results.
type PackageRun struct {
	ImportPath string                 `json:"import_path"`
	Status     PackageStatus          `json:"status"`
	Tests      map[string]TestOutcome `json:"tests"`
	Output     string                 `json:"output,omitempty"`
}

// SuiteRun is the test results of one tree.
type SuiteRun struct {
	Packages  []PackageRun `json:"packages"`
	GoVersion string       `json:"go_version"`
	Flags     []string     `json:"flags"`
}

// Package returns the run of the package with import path p, or nil.
func (s *SuiteRun) Package(p string) *PackageRun {
	if s == nil {
		return nil
	}
	for i := range s.Packages {
		if s.Packages[i].ImportPath == p {
			return &s.Packages[i]
		}
	}
	return nil
}

// TestRef names a top-level test.
type TestRef struct {
	Package string `json:"package"`
	Test    string `json:"test"`
}

// SuiteDiff compares the base and head test results.
type SuiteDiff struct {
	BaseAvailable   bool      `json:"base_available"`
	Added           []TestRef `json:"added"`
	Removed         []TestRef `json:"removed"`
	NewlyFailing    []TestRef `json:"newly_failing"`
	Fixed           []TestRef `json:"fixed"`
	NewlySkipped    []TestRef `json:"newly_skipped"`
	StillFailing    []TestRef `json:"still_failing"`
	Flaky           []TestRef `json:"flaky"`
	BuildBroken     []string  `json:"build_broken"`     // build at base, not at head
	BrokenBoth      []string  `json:"broken_both"`      // build on neither side: nothing ran
	PackageFailures []string  `json:"package_failures"` // failed with no failing test
	HeadTests       int       `json:"head_tests"`
	HeadPassing     int       `json:"head_passing"`
}

// EditKind is how a pre-existing test changed.
type EditKind string

const (
	EditRemoved           EditKind = "removed"
	EditBodyChanged       EditKind = "body-changed"
	EditAssertionsReduced EditKind = "assertions-reduced"
	EditSkipAdded         EditKind = "skip-added"
	EditTestdataChanged   EditKind = "testdata-changed"
)

// TestEdit is a change to a test that existed at the base.
type TestEdit struct {
	Path             string   `json:"path"`
	Test             string   `json:"test,omitempty"`
	Kind             EditKind `json:"kind"`
	Line             int      `json:"line,omitempty"`
	AssertionsBefore int      `json:"assertions_before"`
	AssertionsAfter  int      `json:"assertions_after"`
}

// TestAt names a test function and where it is declared.
type TestAt struct {
	Path string `json:"path"`
	Test string `json:"test"`
	Line int    `json:"line"`
}

// FileCoverage is how many changed lines of a file tests executed.
type FileCoverage struct {
	Path         string      `json:"path"`
	ChangedLines int         `json:"changed_lines"`
	CoveredLines int         `json:"covered_lines"`
	Uncovered    []LineRange `json:"uncovered,omitempty"`
	Measured     bool        `json:"measured"`
	Reason       string      `json:"reason,omitempty"`
}

// MutantStatus is the outcome of one mutant.
type MutantStatus string

const (
	Killed       MutantStatus = "killed"
	Survived     MutantStatus = "survived"
	NoCoverage   MutantStatus = "no_coverage"
	CompileError MutantStatus = "compile_error"
	Timeout      MutantStatus = "timeout"
	ToolError    MutantStatus = "tool_error"
	NotRun       MutantStatus = "not_run"
	Ignored      MutantStatus = "ignored"
)

// Mutant is one deliberate fault and what the tests made of it.
type Mutant struct {
	ID          string       `json:"id"`
	Path        string       `json:"path"`
	Package     string       `json:"package"`
	Operator    string       `json:"operator"`
	Original    string       `json:"original"`
	Replacement string       `json:"replacement"`
	Line        int          `json:"line"`
	Col         int          `json:"col"`
	EndLine     int          `json:"end_line"`
	EndCol      int          `json:"end_col"` // exclusive
	Status      MutantStatus `json:"status"`
	Reason      string       `json:"reason,omitempty"`
	KilledBy    []string     `json:"killed_by,omitempty"`
	TestsRun    int          `json:"tests_run"`
	DurationMS  int64        `json:"duration_ms"`
	Hint        string       `json:"hint,omitempty"`
	Snippet     string       `json:"snippet"` // the source line before mutation
}

// SkippedFile is a changed file that was not mutated, and why.
type SkippedFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Suppression is a line excluded with a trysquare:ignore comment.
type Suppression struct {
	Path          string `json:"path"`
	Line          int    `json:"line"`
	Reason        string `json:"reason"`
	AddedInChange bool   `json:"added_in_change"`
}

// Mutation is the mutation testing result of a run.
type Mutation struct {
	Mutants      []Mutant             `json:"mutants"`
	Counts       map[MutantStatus]int `json:"counts"`
	Score        *float64             `json:"score,omitempty"` // (killed+timeout)/(killed+timeout+survived)
	Complete     bool                 `json:"complete"`
	MaxPerRun    int                  `json:"max_per_run"`
	Skipped      []SkippedFile        `json:"skipped,omitempty"`
	Suppressions []Suppression        `json:"suppressions,omitempty"`
	ToolErrors   []string             `json:"tool_errors,omitempty"`
}

// SurvivorTrend tracks surviving mutants across two runs by ID.
type SurvivorTrend struct {
	Fixed     []string `json:"fixed"`
	Persisted []string `json:"persisted"`
	New       []string `json:"new"`
	Gone      []string `json:"gone"`    // the code they mutated changed
	Unknown   []string `json:"unknown"` // not evaluated this time
}

// Trend compares a run with the previous run of the same series.
type Trend struct {
	PreviousRunID   string        `json:"previous_run_id"`
	Survivors       SurvivorTrend `json:"survivors"`
	SurvivorsBefore int           `json:"survivors_before"`
	SurvivorsAfter  int           `json:"survivors_after"`
	RiskBefore      Level         `json:"risk_before"`
	RiskAfter       Level         `json:"risk_after"`
	EditsBefore     int           `json:"edits_before"`
	EditsAfter      int           `json:"edits_after"`
	CoveredBefore   int           `json:"covered_before"`
	CoveredAfter    int           `json:"covered_after"`
	ChangedBefore   int           `json:"changed_before"`
	ChangedAfter    int           `json:"changed_after"`
	// PreviousUntested is set when the previous run did no mutation
	// testing, so survivors cannot be compared.
	PreviousUntested bool `json:"previous_untested,omitempty"`
}

// Severity is how much a reason weighs in the verdict.
type Severity string

const (
	SeverityFail Severity = "fail"
	SeverityWarn Severity = "warn"
	SeverityInfo Severity = "info"
)

// Reason explains part of a verdict.
type Reason struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

// Verdict results and statuses.
const (
	ResultPass = "pass"
	ResultWarn = "warn"
	ResultFail = "fail"

	StatusComplete   = "complete"
	StatusIncomplete = "incomplete"
	StatusStale      = "stale"
)

// Verdict is the outcome of a run.
type Verdict struct {
	Result  string   `json:"result"` // pass, warn or fail
	Status  string   `json:"status"` // complete, incomplete or stale
	Reasons []Reason `json:"reasons"`
}

// RunKey identifies the inputs of a run, so an unchanged tree is not
// verified twice.
type RunKey struct {
	Fingerprint  string `json:"fingerprint"`
	BaseSHA      string `json:"base_sha"`
	ConfigDigest string `json:"config_digest"`
	Options      string `json:"options"` // "nomut", or "full" plus any ";max=N", ";timeout=D", ";stryker"
}

// ToolInfo records the versions a run used.
type ToolInfo struct {
	Version    string `json:"version"`
	GoVersion  string `json:"go_version,omitempty"`
	GitVersion string `json:"git_version,omitempty"`
}

// Evidence is the full record of one run.
type Evidence struct {
	Schema       string     `json:"schema"`
	RunID        string     `json:"run_id"`
	Series       string     `json:"series"`
	Key          RunKey     `json:"key"`
	Tool         ToolInfo   `json:"tool"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   time.Time  `json:"finished_at"`
	Base         Base       `json:"base"`
	Head         Head       `json:"head"`
	ConfigDigest string     `json:"config_digest"`
	ConfigSource string     `json:"config_source"` // base, head or default
	Changes      ChangeSet  `json:"changes"`
	Risk         Risk       `json:"risk"`
	Suite        *SuiteDiff `json:"suite,omitempty"`
	TestEdits    []TestEdit `json:"test_edits,omitempty"`
	// Unasserted lists tests the change adds that assert nothing.
	Unasserted []TestAt          `json:"new_tests_without_assertions,omitempty"`
	Coverage   []FileCoverage    `json:"coverage,omitempty"`
	Mutation   *Mutation         `json:"mutation,omitempty"`
	Trend      *Trend            `json:"trend,omitempty"`
	Verdict    Verdict           `json:"verdict"`
	NotChecked []string          `json:"not_checked,omitempty"`
	Files      map[string]string `json:"files,omitempty"` // bundle file -> "sha256:<hex>"
}
