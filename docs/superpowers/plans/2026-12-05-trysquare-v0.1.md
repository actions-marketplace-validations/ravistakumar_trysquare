# trysquare v0.1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build trysquare v0.1: one Go binary that verifies a change to a Go repository with diff-scoped mutation testing, a test-suite diff against the base commit, run-over-run trend, risk by change type and an evidence bundle, served as a CLI, an MCP server and a GitHub Action.

**Architecture:** A pipeline of mostly pure stages over shared types in `internal/evidence`. Side effects live at the edges: `internal/procx` runs processes, `internal/gitx` reads git, `internal/golang` drives the Go toolchain, `internal/store` writes the bundle. Tests and mutants run in snapshot copies of base and head; mutants are compiled through `go test -overlay`, so the working tree is never modified.

**Tech Stack:** Go 1.25+ (developed on 1.27), standard library, `github.com/modelcontextprotocol/go-sdk` v1.9.0 (only in `internal/mcpserver`), `go.yaml.in/yaml/v3` v3.0.6 (only in `internal/config`), git CLI, GoReleaser, GitHub Actions.

**Spec:** `docs/superpowers/specs/2026-12-05-trysquare-design.md`

## Global Constraints

- Module path `github.com/ravistakumar/trysquare`; `go.mod` says `go 1.25.0`.
- Licence Apache-2.0 (already committed).
- No LLM calls and no network use in the binary. Only `git` and `go` are executed.
- Linux and macOS only. Unix process groups (`syscall.SysProcAttr{Setpgid: true}`) are fine.
- Default limits: 1 mutant per changed line, 40 mutants per run, up to 3 candidates tried per line, whole-run timeout 15m, `go test` timeout 10m, MCP wait capped at 50s, top 10 survivors in summaries.
- Exit codes: 0 for pass and warn, 1 for fail, 2 for a tool error.
- Store directory defaults to `<repo>/.trysquare`, which contains a `.gitignore` of `*`.
- The bundle holds snippets, never whole files; full source appears only in the opt-in Stryker export.
- Config is read from the base commit; head edits to `trysquare.yaml` are reported, not applied.
- Code style follows the sibling holdfast repo: package doc comments explain why, table tests with failure messages of the form `got X, want Y` plus context, no testify.
- All git invocations set `GIT_OPTIONAL_LOCKS=0`, `LC_ALL=C`, and the forced options in Task 6.
- Every commit message ends with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Local commits only; no push.
- Dev environment in the authoring sandbox (not committed): `GOCACHE`, `GOMODCACHE` and `GOFLAGS=-modcacherw` pointed at a scratch directory, with `GOPROXY=off` (dependencies were already in that module cache).

## Review Focus

1. **A repo with no commits** (holdfast today): base resolves to the empty tree, every file is "added", the suite diff says "no base", and nothing crashes. Test in Task 6 and Task 16.
2. **A package that does not build at head**: the suite diff reports `build_broken`, its mutants are `not_run` with a reason, and the verdict is fail, not a tool error. Test in Task 13 and Task 19.
3. **Paths with spaces or non-ASCII names, and user git config that changes diff output** (`diff.noprefix`, `color.ui=always`, `core.quotepath`, `diff.external`): the change set is still exact. Test in Task 7.
4. **A mutant that hangs** (infinite loop) or a test that never ends: classified `timeout`, the process group is killed, the run continues. Test in Task 18.
5. **The working tree changing during a run** (an agent keeps editing): the run is marked `stale`, not reported as fresh. Test in Task 23.

---

## File Structure

| File | Responsibility |
|---|---|
| `cmd/trysquare/main.go` | Subcommand dispatch, flags, exit codes |
| `internal/version/version.go` | `Version` set by ldflags |
| `internal/procx/procx.go` | Run a process in its own group, kill the group on cancel |
| `internal/gotool/events.go` | Parse `go test -json`; collect per-package results |
| `internal/gotool/runner.go` | Run `go` in a directory with correct `PWD` |
| `internal/testrepo/testrepo.go` | Test helper: fixture git repos and Go modules |
| `internal/evidence/evidence.go` | All shared types; schema constant |
| `internal/gitx/repo.go` | Open repo, run git, read file at commit, series name |
| `internal/gitx/base.go` | Base resolution |
| `internal/gitx/diff.go` | Change set |
| `internal/gitx/snapshot.go` | Head and base snapshots, fingerprint |
| `internal/risk/glob.go`, `risk.go` | Path rules, levels, look-here-first |
| `internal/config/config.go` | `trysquare.yaml` parse, defaults, load from base |
| `internal/golang/workspace.go` | `go list`, nested modules, impacted packages |
| `internal/golang/suite.go` | Run suites, flaky rerun |
| `internal/golang/cover.go` | Coverage profile parsing |
| `internal/golang/mutrun.go` | Baseline, canary, mutant runs, classification |
| `internal/golang/riskrules.go` | Go syntax risk rules |
| `internal/golang/mutate/mutate.go` | Candidates, apply, ID |
| `internal/golang/mutate/hint.go` | Per-operator hints |
| `internal/golang/testscan/testscan.go` | Test inventory and edit detection |
| `internal/suitediff/suitediff.go` | Pure base-vs-head comparison |
| `internal/verdict/verdict.go` | Pure decision |
| `internal/report/markdown.go`, `summary.go`, `stryker.go` | Pure renderers |
| `internal/store/store.go`, `trend.go` | Bundle, run index, lock, retention, trend |
| `internal/pipeline/pipeline.go` | Stage orchestration, progress, staleness |
| `internal/mcpserver/manager.go`, `server.go` | Background runs and MCP tools |
| `action.yml`, `scripts/action.sh` | Composite GitHub Action |
| `.goreleaser.yaml`, `.github/workflows/ci.yml` | Release and CI |
| `README.md`, `docs/*.md` | User docs |

---

## Milestone 0: Exec spine

### Task 1: Module scaffold and CLI skeleton

**Files:**
- Create: `go.mod`, `.gitignore`, `internal/version/version.go`, `cmd/trysquare/main.go`, `.github/workflows/ci.yml`
- Test: `cmd/trysquare/main_test.go`

**Interfaces:**
- Produces: `func run(args []string, stdout, stderr io.Writer) int` in `cmd/trysquare` (main calls `os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))`); `version.Version string` (default `"dev"`).

- [ ] **Step 1: Write the failing test**

```go
func TestVersionCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"version"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if !strings.HasPrefix(out.String(), "trysquare dev") {
		t.Fatalf("got %q, want it to start with %q", out.String(), "trysquare dev")
	}
}

func TestUnknownCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"frobnicate"}, &out, &errb); code != 2 {
		t.Fatalf("got exit %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "usage:") {
		t.Fatalf("stderr %q has no usage text", errb.String())
	}
}
```

- [ ] **Step 2: Run to see it fail.** `go test ./cmd/trysquare/` → FAIL (no module / undefined `run`).
- [ ] **Step 3: Implement.** `go mod init github.com/ravistakumar/trysquare`, set `go 1.25.0`. `run` dispatches on `args[0]`; `version` prints `trysquare <Version> (<runtime.Version()> <GOOS>/<GOARCH>)\n`. Unknown or missing command prints usage listing `verify assess mcp report runs version` to stderr and returns 2. `.gitignore`: `/trysquare`, `/dist/`, `.trysquare/`. CI workflow: on push and pull_request, matrix `ubuntu-latest, macos-latest`, `actions/checkout@v7`, `actions/setup-go@v7` with `go-version-file: go.mod`, then `go vet ./...` and `go test ./...`.
- [ ] **Step 4: Run to see it pass.** `go test ./cmd/trysquare/` → PASS.
- [ ] **Step 5: Commit.** `git add -A && git commit -m "feat: scaffold module and CLI skeleton"`

### Task 2: Process runner

**Files:**
- Create: `internal/procx/procx.go`
- Test: `internal/procx/procx_test.go`

**Interfaces:**
- Produces:
```go
type Cmd struct {
	Name  string
	Args  []string
	Dir   string    // also exported to the child as PWD
	Env   []string  // full environment; nil means os.Environ()
	Stdin io.Reader
	Grace time.Duration // after ctx is done: SIGTERM the group, wait Grace (default 2s), then SIGKILL
}
type Result struct {
	ExitCode int  // -1 if killed by signal
	Killed   bool // true if we killed it because ctx ended
}
var ErrNotFound = errors.New("executable not found on PATH")
func Run(ctx context.Context, c Cmd, stdout, stderr io.Writer) (Result, error) // error only when the process could not start
func Output(ctx context.Context, c Cmd) (stdout []byte, stderr []byte, res Result, err error)
```

- [ ] **Step 1: Write the failing tests**
  - `TestRunExitCode`: `sh -c "exit 3"` → `ExitCode == 3`, `err == nil`.
  - `TestRunSetsPWD`: `sh -c 'printf %s "$PWD"'` with `Dir: t.TempDir()` → stdout equals `Dir`.
  - `TestRunKillsProcessGroup`: `sh -c 'sleep 30 & echo $!; wait'` with a context cancelled after 200ms → returns within 5s, `Killed == true`, and the printed child PID no longer exists (`syscall.Kill(pid, 0)` returns `ESRCH`).
  - `TestRunNotFound`: `Name: "trysquare-no-such-binary"` → `errors.Is(err, ErrNotFound)`.
- [ ] **Step 2: Run to see them fail.** `go test ./internal/procx/` → FAIL.
- [ ] **Step 3: Implement.** `exec.LookPath` first (wrap `ErrNotFound`). `SysProcAttr{Setpgid: true}`; a goroutine waits on `ctx.Done()` then signals `-pgid` with SIGTERM, then SIGKILL after `Grace`. Set `cmd.WaitDelay = Grace + time.Second` so pipes held by grandchildren cannot block `Wait`.
- [ ] **Step 4: Run to see them pass.** `go test -race ./internal/procx/` → PASS.
- [ ] **Step 5: Commit.** `feat(procx): run processes in their own group`

### Task 3: `go test -json` parser and per-package results

**Files:**
- Create: `internal/gotool/events.go`, `internal/gotool/testdata/*.jsonl`
- Test: `internal/gotool/events_test.go`

**Interfaces:**
- Produces:
```go
type Event struct {
	Time        time.Time
	Action      string // includes "text" for a line that is not JSON
	Package     string
	ImportPath  string
	Test        string
	Elapsed     float64
	Output      string
	OutputType  string
	FailedBuild string
	Key, Value, Path string
}
func ParseEvents(r io.Reader, fn func(Event)) error // never fails on unknown actions or fields

type Outcome string
const (
	Pass        Outcome = "pass"
	Fail        Outcome = "fail"
	Skip        Outcome = "skip"
	Interrupted Outcome = "interrupted" // started, no terminal event
)
type TestResult struct {
	Name    string
	Outcome Outcome
	Elapsed float64
	Output  string // last 4 KiB of this test's output
}
type PackageResult struct {
	ImportPath  string
	Ran         bool   // the test binary started: any run/output-from-test/pass/fail event after build
	BuildFailed bool
	BuildOutput string // last 8 KiB
	Outcome     Outcome // package-level terminal action; "" if none
	NoTests     bool    // "no test files"
	TimedOut    bool    // output contains "panic: test timed out after"
	Panicked    bool    // output contains "panic: " outside a timeout
	Elapsed     float64
	Tests       map[string]*TestResult // top-level tests only
	Subtests    int                     // count of subtest terminal events, informational
}
func Collect(events []Event) map[string]*PackageResult
```

- [ ] **Step 1: Write the failing tests.** Recorded streams in `testdata/`, one table row each, asserting on `Collect`:
  - `pass.jsonl`: two passing tests → both `Pass`, package `Pass`, `Ran`.
  - `fail.jsonl`: `TestA` fails → `Tests["TestA"].Outcome == Fail`, package `Fail`.
  - `skip.jsonl`: skipped test → `Skip`.
  - `subtests.jsonl`: `TestT/case_1` fails, so `TestT` fails → only `TestT` in `Tests`, `Subtests == 2`.
  - `pause_cont.jsonl`: parallel test with `pause`/`cont` → final `Pass`.
  - `build_fail.jsonl` (Go 1.24+ format: `build-output`, `build-fail` keyed by `ImportPath`, then `fail` with `FailedBuild`) → `BuildFailed`, `!Ran`, `BuildOutput` contains the compiler message.
  - `build_fail_legacy.txt` (old toolchain: plain `# pkg` lines and `FAIL pkg [build failed]`) → `BuildFailed` via `text` events.
  - `timeout.jsonl`: test with `run` and no terminal event, output `panic: test timed out after 5s` → `TimedOut`, test `Interrupted`.
  - `unknown_action.jsonl`: contains `{"Action":"attr",...}` and `{"Action":"futurething","NewField":1}` → parses without error, other results unaffected.
  - `no_tests.jsonl`: `? pkg [no test files]` output → `NoTests`.
- [ ] **Step 2: Run to see them fail.** `go test ./internal/gotool/` → FAIL.
- [ ] **Step 3: Implement.** Line scanner with a 1 MiB max token; lines not starting with `{` or failing to unmarshal become `Event{Action: "text", Output: line}`. In `Collect`, key packages by `Package`, or by `ImportPath` for build events; a `text` line matching `^FAIL\s+(\S+)\s+\[build failed\]` sets `BuildFailed` on that package and `# <pkg>` lines feed its `BuildOutput`. Top-level test = name without `/`.
- [ ] **Step 4: Run to see them pass.** `go test ./internal/gotool/` → PASS.
- [ ] **Step 5: Commit.** `feat(gotool): parse go test -json into per-package results`

### Task 4: Go runner and fixture-repo helper

**Files:**
- Create: `internal/gotool/runner.go`, `internal/testrepo/testrepo.go`
- Test: `internal/gotool/runner_test.go`, `internal/testrepo/testrepo_test.go`

**Interfaces:**
- Consumes: `procx.Run`, `ParseEvents`, `Collect`.
- Produces:
```go
// gotool
type Runner struct {
	Dir   string   // resolved with filepath.EvalSymlinks; used as cmd.Dir and PWD
	GoBin string   // default "go"
	Env   []string // nil means os.Environ()
}
func (r Runner) Test(ctx context.Context, args []string) ([]Event, procx.Result, []byte /*stderr*/, error) // runs: go test -json <args>
func (r Runner) Output(ctx context.Context, args ...string) ([]byte, error)                               // runs: go <args>; error includes stderr on non-zero exit
func (r Runner) Version(ctx context.Context) (string, error)                                               // "go1.27.0"

// testrepo
type Repo struct{ Dir string }
func New(t testing.TB) *Repo                       // git init in t.TempDir(), hermetic git env
func (r *Repo) Write(t testing.TB, path, content string)
func (r *Repo) Remove(t testing.TB, path string)
func (r *Repo) Git(t testing.TB, args ...string) string
func (r *Repo) Commit(t testing.TB, msg string) string // git add -A; commit; returns SHA
func (r *Repo) GoModule(t testing.TB, module string)   // writes go.mod: "module <m>\n\ngo 1.24\n"
func GitEnv() []string // os.Environ() + GIT_CONFIG_GLOBAL=/dev/null, GIT_CONFIG_NOSYSTEM=1, GIT_AUTHOR_*/GIT_COMMITTER_* fixed name, email and date 2026-01-01T00:00:00Z
```

- [ ] **Step 1: Write the failing tests**
  - `TestRunnerTestPassAndFail` (gotool): a `testrepo` module with `a_test.go` holding `TestOK` (passes) and `TestBad` (fails); `r.Test(ctx, []string{"-count=1", "./..."})` → `Collect` shows `TestOK` `Pass`, `TestBad` `Fail`, exit code 1.
  - `TestRunnerVersion`: matches `^go1\.\d+`.
  - `TestRepoCommit` (testrepo): write, commit, `git log --oneline` has one line; commit SHAs are identical across two runs (fixed dates make them deterministic).
- [ ] **Step 2: Run to see them fail.** `go test ./internal/gotool/ ./internal/testrepo/` → FAIL.
- [ ] **Step 3: Implement.** `testrepo.New` runs `git init -q -b main --template=`. `Runner` sets `PWD` to the resolved `Dir`.
- [ ] **Step 4: Run to see them pass.** Same command → PASS.
- [ ] **Step 5: Commit.** `feat(gotool): go runner and fixture repo helper`

---

## Milestone 1: Change set and path risk

### Task 5: Shared evidence types

**Files:**
- Create: `internal/evidence/evidence.go`
- Test: `internal/evidence/evidence_test.go`

**Interfaces:**
- Produces (exact names and JSON tags; every later task uses these):
```go
const Schema = "trysquare.evidence/v1"

type Level string // "low" < "medium" < "high" < "critical"
const (LevelLow Level = "low"; LevelMedium = "medium"; LevelHigh = "high"; LevelCritical = "critical")
func (l Level) Rank() int          // low 1 … critical 4; "" 0
func MaxLevel(a, b Level) Level
func ParseLevel(s string) (Level, error)

type LineRange struct{ Start int `json:"start"`; End int `json:"end"` } // 1-based, inclusive
func Lines(rs []LineRange) []int     // expand, sorted, deduplicated

type BaseKind string // "flag","env","remote-default","local-default","head","empty"
type Base struct { Kind BaseKind `json:"kind"`; Ref string `json:"ref,omitempty"`; SHA string `json:"sha"` }
type Head struct { Commit string `json:"commit,omitempty"`; Dirty bool `json:"dirty"`; Fingerprint string `json:"fingerprint"` }

type FileStatus string // "added","modified","deleted","renamed"
type FileChange struct {
	Path, OldPath string; Status FileStatus; Binary bool
	Added []LineRange          // head line numbers of added/changed lines
	AddedLines, DeletedLines int
}
type ChangeSet struct { Files []FileChange `json:"files"`; AddedLines, DeletedLines int }

type Finding struct { Kind string; Level Level; Path string; Lines []LineRange `json:"lines,omitempty"`; Reason string }
type FileRisk struct { Path string; Level Level }
type Focus struct { Path string; Lines LineRange; Reasons []string }
type Risk struct { Level Level; Files []FileRisk; Findings []Finding; LookHereFirst []Focus }

type TestOutcome string // "pass","fail","skip","interrupted","flaky"
type PackageStatus string // "pass","fail","build-failed","no-tests","missing","timeout"
type PackageRun struct { ImportPath string; Status PackageStatus; Tests map[string]TestOutcome; Output string `json:"output,omitempty"` }
type SuiteRun struct { Packages []PackageRun; GoVersion string; Flags []string }
type TestRef struct { Package, Test string }
type SuiteDiff struct {
	BaseAvailable bool
	Added, Removed, NewlyFailing, Fixed, NewlySkipped, StillFailing, Flaky []TestRef
	BuildBroken []string   // packages that build at base and not at head
	PackageFailures []string // head package failed without a failing test (panic, TestMain exit, timeout)
	HeadTests, HeadPassing int
}

type EditKind string // "removed","body-changed","assertions-reduced","skip-added","testdata-changed"
type TestEdit struct { Path string; Test string `json:"test,omitempty"`; Kind EditKind; Line int `json:"line,omitempty"`; AssertionsBefore, AssertionsAfter int }

type FileCoverage struct { Path string; ChangedLines, CoveredLines int; Uncovered []LineRange; Measured bool; Reason string `json:"reason,omitempty"` }

type MutantStatus string
const (Killed MutantStatus = "killed"; Survived = "survived"; NoCoverage = "no_coverage"; CompileError = "compile_error"; Timeout = "timeout"; ToolError = "tool_error"; NotRun = "not_run"; Ignored = "ignored")
type Mutant struct {
	ID, Path, Package, Operator, Original, Replacement string
	Line, Col, EndLine, EndCol int     // 1-based; EndCol exclusive
	Status MutantStatus; Reason string `json:"reason,omitempty"`
	KilledBy []string `json:"killed_by,omitempty"`; TestsRun int; DurationMS int64
	Hint string `json:"hint,omitempty"`; Snippet string // the full source line before mutation
}
type SkippedFile struct { Path, Reason string }
type Suppression struct { Path string; Line int; Reason string; AddedInChange bool }
type Mutation struct {
	Mutants []Mutant; Counts map[MutantStatus]int; Score *float64 `json:"score,omitempty"` // (killed+timeout)/(killed+timeout+survived)
	Complete bool; MaxPerRun int; Skipped []SkippedFile; Suppressions []Suppression; ToolErrors []string
}

type SurvivorTrend struct { Fixed, Persisted, New, Gone, Unknown []string } // mutant IDs
type Trend struct {
	PreviousRunID string; Survivors SurvivorTrend; SurvivorsBefore, SurvivorsAfter int
	RiskBefore, RiskAfter Level; EditsBefore, EditsAfter int; CoveredBefore, CoveredAfter, ChangedBefore, ChangedAfter int
}

type Severity string // "fail","warn","info"
type Reason struct { Code string; Severity Severity; Message string }
type Verdict struct { Result string /* pass|warn|fail */; Status string /* complete|incomplete|stale */; Reasons []Reason }

type RunKey struct{ Fingerprint, BaseSHA, ConfigDigest, Options string } // Options: "nomut" or "full"

type Evidence struct {
	Schema, RunID, Series string
	Key RunKey
	Tool struct{ Version, GoVersion, GitVersion string }
	StartedAt, FinishedAt time.Time
	Base Base; Head Head
	ConfigDigest, ConfigSource string // source: "base","head","default"
	Changes ChangeSet; Risk Risk
	Suite *SuiteDiff `json:"suite,omitempty"`; TestEdits []TestEdit
	Coverage []FileCoverage; Mutation *Mutation `json:"mutation,omitempty"`
	Trend *Trend `json:"trend,omitempty"`; Verdict Verdict
	NotChecked []string // plain sentences
	Files map[string]string // bundle file name -> "sha256:<hex>"
}
```
JSON tags are `snake_case` of the field name wherever not shown.

- [ ] **Step 1: Write the failing tests.** `TestLevelOrder` (`MaxLevel(low, high) == high`, `ParseLevel("bogus")` errors), `TestLines` (`[{3,5},{4,6}]` → `[3 4 5 6]`), `TestEvidenceRoundTrip` (marshal a populated value, unmarshal, `reflect.DeepEqual`; and the JSON contains `"run_id"` and `"look_here_first"`).
- [ ] **Step 2: Run to see them fail.** `go test ./internal/evidence/` → FAIL.
- [ ] **Step 3: Implement** the types above.
- [ ] **Step 4: Run to see them pass.**
- [ ] **Step 5: Commit.** `feat(evidence): shared evidence types`

### Task 6: Git access and base resolution

**Files:**
- Create: `internal/gitx/repo.go`, `internal/gitx/base.go`
- Test: `internal/gitx/base_test.go`

**Interfaces:**
- Consumes: `procx.Output`, `evidence.Base`, `testrepo`.
- Produces:
```go
const EmptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
var ErrNotRepo = errors.New("not inside a git work tree")
type Repo struct{ Root string } // resolved absolute path
func Open(ctx context.Context, dir string) (Repo, error)          // git rev-parse --show-toplevel
func (r Repo) Git(ctx context.Context, args ...string) ([]byte, error)
func (r Repo) ReadAt(ctx context.Context, sha, path string) ([]byte, bool, error) // false if absent; sha may be EmptyTree
func (r Repo) HeadCommit(ctx context.Context) (string, bool, error)  // false when HEAD is unborn
func (r Repo) Series(ctx context.Context) string                    // $TRYSQUARE_SERIES, else branch name (works when unborn), else "detached"
func (r Repo) GitVersion(ctx context.Context) string
func ResolveBase(ctx context.Context, r Repo, flag string) (evidence.Base, error)
```
- `Git` always prefixes `-c core.quotepath=off -c color.ui=never -c diff.noprefix=false -c diff.mnemonicPrefix=false -c diff.relative=false -c diff.external= -c core.fsmonitor=false` and sets `GIT_OPTIONAL_LOCKS=0`, `LC_ALL=C`, `GIT_PAGER=cat`.
- Resolution order: flag (must resolve to a commit, else error), `$TRYSQUARE_BASE`, `refs/remotes/origin/HEAD` target, local `main` then `master`, `HEAD`, `EmptyTree`. For every ref candidate when HEAD exists, the base SHA is `git merge-base <ref> HEAD`; with an unborn HEAD a ref candidate is skipped.

- [ ] **Step 1: Write the failing tests** (table over fixture repos):
  - no commits → `Kind == "empty"`, `SHA == EmptyTree`.
  - one commit on `main`, no remote → `local-default`, SHA = that commit.
  - feature branch two commits ahead of `main` → `local-default`, SHA = the fork point.
  - remote: clone a fixture with `git clone` so `origin/HEAD` exists, commit on a branch → `remote-default`.
  - `--base HEAD~1` → `flag`; `--base nope` → error naming `nope`.
  - `TRYSQUARE_BASE=<sha>` (via `t.Setenv`) → `env`.
  - `ReadAt(EmptyTree, "go.mod")` → absent, no error.
  - `Open` on a non-repo temp dir → `errors.Is(err, ErrNotRepo)`.
- [ ] **Step 2: Run to see them fail.** `go test ./internal/gitx/` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.**
- [ ] **Step 5: Commit.** `feat(gitx): repo access and base resolution`

### Task 7: Change set

**Files:**
- Create: `internal/gitx/diff.go`
- Test: `internal/gitx/diff_test.go`

**Interfaces:**
- Produces: `func Diff(ctx context.Context, r Repo, base evidence.Base) (evidence.ChangeSet, error)` — base tree vs the working tree, plus untracked non-ignored files as `added`.
- Method: run `git diff --name-status -z --find-renames <base>` for the file list and `git diff --unified=0 --no-textconv --find-renames <base>` for hunks with the same options; pair the Nth `diff --git` section with the Nth name-status entry (so paths are never parsed from patch headers). Hunk header `@@ -a,b +c,d @@` adds range `[c, c+d-1]` when `d > 0` (`d` defaults to 1). Untracked: `git ls-files --others --exclude-standard -z`; whole file is one range; binary when the first 8000 bytes hold a NUL. `Files` sorted by path.

- [ ] **Step 1: Write the failing tests:**
  - modified file with two hunks → two ranges, exact line numbers.
  - pure deletion inside a file → no ranges, `DeletedLines` counted.
  - deleted file → `deleted`, no ranges.
  - rename with edit → `renamed`, `OldPath` set, only edited lines in `Added`.
  - untracked `new dir/ünï code.go` (space and non-ASCII) → `added`, full range.
  - binary untracked file → `Binary`, no ranges.
  - hostile repo-local config (`diff.noprefix=true`, `color.ui=always`, `core.quotepath=true`, `diff.external=false`, `diff.mnemonicPrefix=true`) → same result as without it.
  - no commits, three untracked files → three `added`.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./internal/gitx/`
- [ ] **Step 5: Commit.** `feat(gitx): exact change set from git diff`

### Task 8: Path risk rules

**Files:**
- Create: `internal/risk/glob.go`, `internal/risk/risk.go`
- Test: `internal/risk/glob_test.go`, `internal/risk/risk_test.go`

**Interfaces:**
- Consumes: `evidence.ChangeSet`, `evidence.Finding`, `evidence.Level`.
- Produces:
```go
func Match(pattern, path string) bool // "/"-separated; "*" within a segment, "**" across segments; a pattern without "/" matches the base name
type PathRule struct{ Kind string; Patterns []string; Level evidence.Level; Reason string }
var DefaultRules []PathRule
func AssessPaths(cs evidence.ChangeSet, rules []PathRule) []evidence.Finding // one finding per (file, kind)
func Summarize(cs evidence.ChangeSet, findings []evidence.Finding) evidence.Risk // Files, Level; LookHereFirst left empty
type Gaps struct{ Survivors map[string]int; Uncovered map[string]int } // per path
func LookHereFirst(r evidence.Risk, cs evidence.ChangeSet, g Gaps, n int) []evidence.Focus
```
- `DefaultRules` (kind, patterns, level, reason):

| Kind | Patterns | Level | Reason |
|---|---|---|---|
| `dependency-manifest` | `go.mod go.sum package.json package-lock.json pnpm-lock.yaml yarn.lock requirements*.txt pyproject.toml poetry.lock Cargo.toml Cargo.lock Gemfile Gemfile.lock` | medium | dependency change: new code runs in your build |
| `ci-config` | `.github/workflows/** .gitlab-ci.yml .circleci/** Jenkinsfile azure-pipelines.yml` | high | changes what CI runs and with which permissions |
| `build-config` | `Makefile Dockerfile Dockerfile.* .goreleaser.yml .goreleaser.yaml` | medium | changes how the software is built or shipped |
| `migration` | `**/migrations/** **/migrate/** *.sql` | high | data migration: often irreversible |
| `infra` | `*.tf *.tfvars **/k8s/** **/helm/** **/charts/** kustomization.yaml` | high | infrastructure change |
| `security-sensitive` | any path segment (case-insensitive, without extension) in `auth authn authz crypto secret secrets session sessions token tokens password passwords permission permissions acl oauth jwt tls cert certs` | high | security-sensitive area |
| `verification-config` | `trysquare.yaml` | high | changes the verification rules; ignored for this run |
| `generated` | `*.pb.go *_gen.go zz_generated*.go` | low | generated: review the generator input instead |
| `docs` | `*.md docs/**` | low | documentation |
| `tests` | `*_test.go **/testdata/**` | low | test code |

- File level = highest finding level, raised one step (to at most critical) when a file has two or more distinct kinds at high. Files with no finding are `low`. Overall level = highest file level.
- `LookHereFirst`: rank files with any finding or gap by (level rank, survivors + uncovered, changed lines) descending, then path; take `n` (5); `Lines` spans the file's first to last changed line; `Reasons` lists finding reasons, then `"N surviving mutants"`, then `"N changed lines not covered by any test"`.

- [ ] **Step 1: Write the failing tests.** Glob table (`**/migrations/**` matches `db/migrations/001.sql` and not `db/migrationsx/a`; `*.sql` matches `a/b/c.sql`; `go.mod` does not match `vendor/x/go.mod.bak`). Risk table: `go.mod` → medium dependency finding; `internal/auth/session.go` → one `security-sensitive` finding, level high; a file matching `ci-config` and `security-sensitive` (`.github/workflows/auth.yml`) → critical; `README.md` → low; overall level = max. `LookHereFirst` ordering with gaps.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./internal/risk/`
- [ ] **Step 5: Commit.** `feat(risk): path rules, levels and look-here-first`

### Task 9: Config

**Files:**
- Create: `internal/config/config.go`
- Test: `internal/config/config_test.go`

**Interfaces:**
- Consumes: `gitx.Repo.ReadAt`, `risk.PathRule`, `evidence.Base`.
- Produces:
```go
type Duration time.Duration // YAML string like "10m"
type Config struct {
	Version  int      `yaml:"version"`
	Base     string   `yaml:"base"`
	Ignore   []string `yaml:"ignore"`   // glob patterns excluded from analysis, reported in NotChecked
	Test     struct{ Flags []string `yaml:"flags"`; Timeout Duration `yaml:"timeout"` } `yaml:"test"`
	Mutation struct{ MaxPerRun int `yaml:"max_per_run"`; Timeout Duration `yaml:"timeout"`; Disable []string `yaml:"disable"` } `yaml:"mutation"`
	FailOn   struct{ Survivors, TestEdits, UncoveredLines bool; Risk string } `yaml:"fail_on"` // yaml keys: survivors, test_edits, uncovered_lines, risk
	Risk     struct{ Paths []struct{ Pattern, Level, Reason string } `yaml:"paths"` } `yaml:"risk"`
}
func Default() Config // Version 1, Test.Timeout 10m, Mutation.MaxPerRun 40, Mutation.Timeout 15m
func Parse(data []byte) (Config, error) // KnownFields(true); merges onto Default(); validates
func (c Config) Rules() []risk.PathRule  // DefaultRules + configured paths (kind "configured")
type Loaded struct { Config Config; Source string /* base|head|default */; Digest string; ChangedInHead bool }
func Load(ctx context.Context, r gitx.Repo, base evidence.Base) (Loaded, error)
```
- `Load`: read `trysquare.yaml` at the base commit; if absent there (or base is the empty tree), use the working tree's copy (`Source: "head"`); else `Default()`. `ChangedInHead` is true when the working-tree bytes differ from the base bytes. `Digest` is `sha256:<hex>` of the bytes used (or of `"default"`).
- Validation errors name the key: `version` must be 1; `max_per_run` 1..500; `fail_on.risk` empty or a level; `risk.paths[i].level` a level; `test.flags` may not contain `-run`, `-json`, `-overlay`, `-coverprofile`, `-count`.

- [ ] **Step 1: Write the failing tests:** unknown key `mutaton:` → error mentioning `mutaton`; `fail_on: {risk: high}` parses; `max_per_run: 0` errors; defaults applied when the file sets only `ignore`; `Load` takes base bytes when the head edits the file and reports `ChangedInHead`; `Load` with no file anywhere → `Source == "default"`.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement** with `go.yaml.in/yaml/v3` (`go get go.yaml.in/yaml/v3@v3.0.6`).
- [ ] **Step 4: Run to see them pass.** `go test ./internal/config/`
- [ ] **Step 5: Commit.** `feat(config): trysquare.yaml read from the base commit`

### Task 10: Risk-only pipeline and `assess`

**Files:**
- Create: `internal/pipeline/pipeline.go`
- Modify: `cmd/trysquare/main.go`
- Test: `internal/pipeline/pipeline_test.go`, `cmd/trysquare/main_test.go`

**Interfaces:**
- Consumes: Tasks 6–9.
- Produces:
```go
type Progress struct{ Stage string; Done, Total int; Message string }
type Options struct {
	RepoDir, Base, StoreDir, RunID, Series string
	InPlace, NoMutation, RiskOnly, Stryker bool
	MaxMutants int
	Timeout time.Duration
	Now func() time.Time
	Progress func(Progress)
}
func Run(ctx context.Context, o Options) (*evidence.Evidence, error)
```
- With `RiskOnly`: open repo, resolve base, load config, diff, drop ignored paths (listing them in `NotChecked`), path risk, `Summarize`, `LookHereFirst` with no gaps; add a `verification-config` finding when `ChangedInHead`; nothing is written to disk; `Verdict.Status` is `complete`, `Verdict.Result` is `pass` and its only reason is `risk_only` (info).
- CLI: `trysquare assess [--repo DIR] [--base REF] [--json]` prints a short text table (level, file, reasons) or the `evidence.Risk` JSON. Exit 0, or 2 on error with the message on stderr.

- [ ] **Step 1: Write the failing tests.** Pipeline: fixture with committed `go.mod` and an edited `internal/auth/token.go` → `Risk.Level == high`, one `LookHereFirst` entry for that file. CLI: `run([]string{"assess","--repo",dir,"--json"})` → exit 0 and valid JSON with `"level":"high"`; `--repo` on a non-repo → exit 2, stderr contains `not inside a git work tree`.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./internal/pipeline/ ./cmd/trysquare/`; then `go run ./cmd/trysquare assess --repo ../holdfast` prints every holdfast file as added with no error.
- [ ] **Step 5: Commit.** `feat: assess command for risk only`

---

## Milestone 2: Snapshots, suite diff, verdict, report

### Task 11: Snapshots and fingerprint

**Files:**
- Create: `internal/gitx/snapshot.go`
- Test: `internal/gitx/snapshot_test.go`

**Interfaces:**
- Produces:
```go
func HeadFiles(ctx context.Context, r Repo) ([]string, error)           // git ls-files -z --cached --others --exclude-standard, minus files deleted in the work tree, sorted
func Fingerprint(ctx context.Context, r Repo) (string, error)           // "sha256:<hex>" over each head file's path, mode bit (exec or not) and content
func SnapshotHead(ctx context.Context, r Repo, dst string) (fingerprint string, err error) // copies head files, computes the same fingerprint while copying
func SnapshotBase(ctx context.Context, r Repo, sha, dst string) error   // temp GIT_INDEX_FILE + read-tree + checkout-index -a --prefix=dst/; EmptyTree → empty dir
```
- Both write into `dst` only when it does not exist yet: they build into `dst + ".tmp-<pid>"` and rename, so a cached snapshot is reused and a crash never leaves a half-written one. Symlinks are copied as symlinks. The store directory is excluded by its own `.gitignore`.

- [ ] **Step 1: Write the failing tests:** head snapshot contains tracked, modified and untracked files and not ignored ones; `Fingerprint` equals the one `SnapshotHead` returns; editing one byte changes it; base snapshot holds committed content even when the work tree differs; an `export-ignore` file is still present in the base snapshot; repo `.git` is untouched (`git status --porcelain` identical before and after).
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./internal/gitx/`
- [ ] **Step 5: Commit.** `feat(gitx): base and head snapshots`

### Task 12: Go workspace and impacted packages

**Files:**
- Create: `internal/golang/workspace.go`
- Test: `internal/golang/workspace_test.go`

**Interfaces:**
- Consumes: `gotool.Runner`.
- Produces:
```go
type Package struct {
	ImportPath, Name string
	Dir       string // relative to the snapshot root, "/"-separated
	ModuleDir string // relative to the snapshot root; "." for the root module
	GoFiles, CgoFiles, IgnoredGoFiles, TestGoFiles, XTestGoFiles []string // base names
	Imports, TestImports, XTestImports []string
	Error string
}
type Workspace struct { Root string; Modules []string; Packages []*Package }
func Load(ctx context.Context, root string) (*Workspace, error)
func (w *Workspace) PackageOf(relFile string) *Package // by directory; nil if none
func (w *Workspace) Impacted(changed []string) []*Package // packages owning a changed file or a changed file under their testdata/, plus transitive importers via all three import lists; sorted by import path
```
- `Load` finds every `go.mod` under `root` (skipping `vendor`, `testdata`, and directories starting with `.` or `_`) and runs `go list -e -json=ImportPath,Name,Dir,Module,GoFiles,CgoFiles,IgnoredGoFiles,TestGoFiles,XTestGoFiles,Imports,TestImports,XTestImports,Error ./...` in each, decoding the stream with `json.Decoder`. A root with no `go.mod` yields an empty workspace, not an error.

- [ ] **Step 1: Write the failing tests:** module with packages `a`, `b` (imports `a`), `c` (only its test imports `b`), `d` (unrelated): `Impacted(["a/a.go"])` → `a b c`; `Impacted(["a/testdata/x.txt"])` → `a b c`; nested module `tools/` is loaded with `ModuleDir == "tools"`; a file `a/lock_windows.go` appears in `IgnoredGoFiles` on darwin/linux; a package with a syntax error has `Error` set and `Load` still succeeds.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./internal/golang/`
- [ ] **Step 5: Commit.** `feat(golang): workspace loading and impacted packages`

### Task 13: Suite runs

**Files:**
- Create: `internal/golang/suite.go`
- Test: `internal/golang/suite_test.go`

**Interfaces:**
- Consumes: `Workspace`, `gotool.Runner`, `gotool.Collect`.
- Produces:
```go
type SuiteOptions struct { Flags []string; Timeout time.Duration; Rerun bool }
func RunSuite(ctx context.Context, ws *Workspace, importPaths []string, o SuiteOptions) (evidence.SuiteRun, error)
```
- Per module: `go test -json -count=1 -timeout <T> <flags> <import paths in that module>`. Import paths requested but absent from `ws` get status `missing`. Status mapping from `PackageResult`: `BuildFailed` → `build-failed`; `TimedOut` → `timeout`; `NoTests` → `no-tests`; `Outcome == fail` → `fail`; else `pass`. Interrupted tests stay `interrupted`. With `Rerun`, each package's failing top-level tests are rerun once with `-run '^(A|B)$'`; a test that passes on rerun becomes `flaky`. `Output` keeps the last 4 KiB of failure output for failed packages. `GoVersion` from `Runner.Version`.

- [ ] **Step 1: Write the failing tests:** pass/fail/skip mapping; a package that does not compile → `build-failed`; a test that sleeps past `-timeout 2s` → `timeout`; a flaky test (fails when a marker file does not exist, creating it) → `flaky`; a test calling `panic` → package `fail` with the test `fail`; requested path not in the workspace → `missing`.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./internal/golang/ -run Suite`
- [ ] **Step 5: Commit.** `feat(golang): run test suites with flaky rerun`

### Task 14: Suite diff

**Files:**
- Create: `internal/suitediff/suitediff.go`
- Test: `internal/suitediff/suitediff_test.go`

**Interfaces:**
- Produces: `func Diff(base *evidence.SuiteRun, head evidence.SuiteRun) evidence.SuiteDiff` (pure; `base == nil` means no base).
- Rules, per package then per top-level test, all lists sorted:
  - head test absent at base, or package absent at base → `Added`.
  - base test absent at head while the package still runs at head, or head package `missing` → `Removed`.
  - head `fail`/`interrupted` and base `pass`/`skip`/absent → `NewlyFailing` (with no base at all, every head failure is `NewlyFailing` and `BaseAvailable` is false).
  - head `fail` and base `fail` → `StillFailing`; head `pass` and base `fail` → `Fixed`; head `skip` and base `pass` → `NewlySkipped`; head `flaky` → `Flaky` only.
  - head `build-failed` and base not `build-failed` (or no base) → `BuildBroken`.
  - head package `fail` or `timeout` with no failing top-level test → `PackageFailures`.

- [ ] **Step 1: Write the failing tests:** one table row per rule above, plus "base package build-failed and head passes" → its head tests are `Added`, not `Fixed`.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.**
- [ ] **Step 5: Commit.** `feat(suitediff): compare base and head test outcomes`

### Task 15: Verdict, summary and report

**Files:**
- Create: `internal/verdict/verdict.go`, `internal/report/markdown.go`, `internal/report/summary.go`, `internal/report/testdata/*.golden.md`
- Test: `internal/verdict/verdict_test.go`, `internal/report/markdown_test.go`, `internal/report/summary_test.go`

**Interfaces:**
- Produces:
```go
// verdict
type Policy struct { FailOnSurvivors, FailOnTestEdits, FailOnUncovered bool; FailOnRisk evidence.Level }
func PolicyFrom(c config.Config) Policy
func Decide(e *evidence.Evidence, p Policy) evidence.Verdict // keeps e.Verdict.Status if already "stale" or "incomplete"

// report
func Markdown(e *evidence.Evidence) string // whole report <= 60,000 bytes, lists truncated with "… and N more"
type Survivor struct { ID, File string; Line int; Change, TestsRun, Hint string }
type Summary struct {
	RunID, Status, Verdict string; Reasons []string
	Risk evidence.Level; Mutants map[evidence.MutantStatus]int
	Survivors []Survivor; MoreSurvivors int
	TestChanges []string; Uncovered []string // "path:start-end"
	Trend *evidence.SurvivorTrend `json:"trend,omitempty"`
	Next string; ReportPath string `json:"report_path,omitempty"`
}
func Summarize(e *evidence.Evidence, maxSurvivors int) Summary
```
- Reason codes (default severity): `tests_newly_failing` fail, `build_broken` fail, `package_failures` fail, `tests_removed` warn, `tests_newly_skipped` warn, `test_edits` warn (fail with `FailOnTestEdits`), `mutants_survived` warn (fail with `FailOnSurvivors`), `lines_uncovered` warn (fail with `FailOnUncovered`), `risk_with_gaps` warn when the risk level is high or critical and the run found survivors or uncovered lines (fail when `FailOnRisk` is set and the level is at or above it), `config_changed` warn, `suppressions_added` warn, `tool_errors` warn, `flaky_tests` info, `no_base` info, `mutation_skipped` info, `incomplete` info. Result: fail if any reason is fail, else warn if any is warn, else pass. Messages are plain sentences with counts, e.g. `2 surviving mutants on changed lines`.
- `Markdown` follows the reviewer layout in the spec section "What a reviewer sees": heading `## trysquare: <result>, <n> gaps to look at` (or `## trysquare: pass` when there is nothing to look at), the base → head line, signal table, Look here first, Surviving mutants (top 10), What was verified per file, then `<details>` blocks for Test changes, What was not checked, and the bundle digest. A no-base run says `base: none (no commits to compare with)`.
- `Summary.Next`: when survivors exist, `"Strengthen tests to kill the survivors, then call verify again. Editing or removing existing tests is detected and reported."`; when tests newly fail, `"Fix the newly failing tests, then call verify again."`; when pass, `"Nothing to fix. Use get_evidence for the PR description."`.

- [ ] **Step 1: Write the failing tests.** Verdict table: one row per reason code and policy flag. Report: golden files for three fixtures built in code (`warn_full`, `fail_regression`, `no_base_pass`), updated with `go test ./internal/report -update`; a 500-survivor evidence renders under 60,000 bytes with `… and 490 more`. Summary: 12 survivors → 10 listed, `MoreSurvivors == 2`, ordered by path then line.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./internal/verdict/ ./internal/report/`
- [ ] **Step 5: Commit.** `feat: verdict, summary and markdown report`

### Task 16: Bundle store and `verify --no-mutation`

**Files:**
- Create: `internal/store/store.go`
- Modify: `internal/pipeline/pipeline.go`, `cmd/trysquare/main.go`
- Test: `internal/store/store_test.go`, `internal/pipeline/pipeline_test.go`, `cmd/trysquare/verify_test.go`

**Interfaces:**
- Consumes: Tasks 10–15.
- Produces:
```go
// store
type Store struct{ Dir string }
func Open(dir string) (*Store, error) // creates dir, writes ".gitignore" containing "*\n"
func NewRunID(t time.Time, fingerprint string) string // "run_20261205T181203Z_" + first 4 hex chars of the fingerprint
func (s *Store) RunDir(id string) string
func (s *Store) SnapshotDir(kind, key string) string // <dir>/snapshots/<kind>-<key>
func (s *Store) CachePath(name string) string        // <dir>/cache/<name>
func (s *Store) Save(e *evidence.Evidence, files map[string][]byte) error // writes files, sets e.Files digests, then writes evidence.json last
func (s *Store) Load(id string) (*evidence.Evidence, error) // id "latest" allowed
func (s *Store) List() ([]*evidence.Evidence, error)        // newest first
```
- Pipeline (full mode, without mutation): lock-free in this task. Order: open repo → base → config → `Fingerprint`-checked head snapshot (`SnapshotHead` into `SnapshotDir("head", fp[7:23])`, or the repo root with `InPlace`) → diff → path risk → load workspace on head → impacted packages from changed files → base snapshot (`SnapshotDir("base", sha[:12])`) and workspace → base suite, cached in `CachePath("base-tests-<sha256 of sha, sorted import paths, flags, go version>.json")` → head suite with `Rerun` → `suitediff.Diff` → verdict → `report.Markdown` → `Save` with files `evidence.json`, `report.md`, `base-tests.json`, `head-tests.json`. No base (empty tree) skips the base suite. `NoMutation` adds reason `mutation_skipped`. Progress stages: `snapshot`, `changes`, `risk`, `tests-base`, `tests-head`, `report`.
- CLI: `trysquare verify [--repo DIR] [--base REF] [--store DIR] [--in-place] [--no-mutation] [--max-mutants N] [--timeout D] [--json] [--stryker] [--summary-file PATH]`. Prints `report.md` (or `Summary` JSON with `--json`) to stdout, appends `report.md` to `--summary-file` when given, prints progress lines to stderr, exits by verdict.

- [ ] **Step 1: Write the failing tests:**
  - store: `Save` writes the files and `e.Files["report.md"]` equals the sha256 of what is on disk; `.gitignore` is `*`; `Load("latest")` returns the newest.
  - pipeline, regression fixture: base commit has `Add(a,b)` returning `a+b` with a passing test; head changes it to `a-b` → `Verdict.Result == "fail"`, reason `tests_newly_failing`, `Suite.NewlyFailing == [{example.com/calc TestAdd}]`.
  - pipeline, no-commits fixture (all files untracked, passing tests) → `Base.Kind == "empty"`, reason `no_base`, result `pass`.
  - pipeline, head package fails to compile → reason `build_broken`, result `fail`.
  - CLI: `verify --no-mutation` on the regression fixture → exit 1 and stdout contains `## trysquare: fail`; `git status --porcelain` output is identical before and after the run (the store directory ignores itself).
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./...`; then `go run ./cmd/trysquare verify --no-mutation --repo ../holdfast --store $SCRATCH/hf-store` exits 0 with `base: none`.
- [ ] **Step 5: Commit.** `feat: verify without mutation, with evidence bundle`

---

## Milestone 3: Mutation

### Task 17: Mutant candidates (pure)

**Files:**
- Create: `internal/golang/mutate/mutate.go`, `internal/golang/mutate/hint.go`
- Test: `internal/golang/mutate/mutate_test.go`, `internal/golang/mutate/hint_test.go`

**Interfaces:**
- Produces:
```go
type Candidate struct {
	Operator    string // "ROR_BOUNDARY","ROR_NEGATE","ERR","LCR","UOI","AOR","SBR"
	Path        string
	Func        string // "Name", "Recv.Name", or "" at package level; func literals use the enclosing name
	Line, Col, EndLine, EndCol int // 1-based, EndCol exclusive, from fset.PositionFor(pos, false)
	Start, End  int    // byte offsets of Original in src
	Original, Replacement string
	ID          string // "m_" + first 12 hex of sha256(Path|Func|Operator|Original|Replacement|occurrence)
}
type Suppression struct{ Line int; Reason string }
type FileResult struct {
	Candidates   map[int][]Candidate // by line, at most 3 per line, in priority order
	Suppressions []Suppression
	Skipped      string              // non-empty when the whole file is skipped: "generated", "cgo", "parse error: …"
}
func Candidates(path string, src []byte, lines []evidence.LineRange) FileResult
func Apply(src []byte, c Candidate) []byte
func Hint(c Candidate) string
```
- Operators (priority order; ties by column):

| Operator | Original → Replacement |
|---|---|
| `ROR_BOUNDARY` | `<`↔`<=`, `>`↔`>=` |
| `ROR_NEGATE` | `==`↔`!=` |
| `ERR` | last result of a `return` that is the identifier `err` → `nil` |
| `LCR` | `&&`↔`||` |
| `UOI` | `!x` → `x`; `-x` → `x` |
| `AOR` | `+`↔`-`, `*`↔`/`, `%`→`*`; `+=`↔`-=`, `*=`↔`/=`; `++`↔`--` |
| `SBR` | a call statement, or an assignment that is not `:=`, → `if false { <original> }` |

- Only nodes inside function bodies, starting on a changed line. Never: type expressions, array lengths, `const` declarations, `for` post statements, `defer`/`go` statements, statements directly inside a condition-less `for` body, `+` with a string literal operand, arguments of `make`, `len`, `cap`.
- Arid calls (no `SBR`, and no mutants inside their arguments): callee selector whose receiver identifier is `log`, `slog`, `t`, `b`, `tb`, `f` (testing values), or whose receiver name contains `log`, `metric`, `stats`, `trace`, `span` (case-insensitive); methods `Grow`, `Reserve`; `time.Sleep`; `runtime.Gosched`.
- Skip a line whose source has `// trysquare:ignore` (recorded with the text after it as `Reason`); skip a file for `ast.IsGenerated` or `import "C"`.
- Occurrence = index among earlier candidates in the same `Func` with the same `Operator` and `Original`, so IDs survive edits elsewhere in the file.
- `Apply` splices `Replacement` over `src[Start:End]`; line count is unchanged because no replacement adds a newline.
- Hints, filled with the candidate's tokens:

| Operator | Hint |
|---|---|
| `ROR_BOUNDARY` | `No test tells %s from %s here. Add a case where the two sides are equal.` |
| `ROR_NEGATE` | `No test fails when %s becomes %s. Add cases for both outcomes of this comparison.` |
| `ERR` | `No test fails when this error is dropped. Add a case where the call fails and check that the error is returned.` |
| `LCR` | `No test tells %s from %s here. Add a case where exactly one side is true.` |
| `UOI` | `No test fails when %s becomes %s. Add a case for the other branch.` |
| `AOR` | `No test fails when %s becomes %s. Assert on the computed value, not only that the code ran.` |
| `SBR` | `No test fails when this statement is skipped. Assert on its effect.` |

- [ ] **Step 1: Write the failing tests:**
  - operator table: one source snippet per row and per exclusion, asserting the exact `(Operator, Original, Replacement)` list for the changed line.
  - invariants over every candidate of a 200-line sample file: `Apply` keeps the line count, the result parses with `go/parser`, and the bytes outside `[Start, End)` are unchanged.
  - ID stability: adding a function above the target leaves every target ID unchanged; changing the target expression changes its ID.
  - one-line-many-candidates: `return x >= lo && x <= hi` yields `ROR_BOUNDARY` on `>=` first, then `ROR_BOUNDARY` on `<=`, then `LCR`.
  - `// trysquare:ignore flaky clock` suppresses the line and records `"flaky clock"`; a generated file is skipped with `generated`.
  - hints: `ROR_BOUNDARY` on `<` gives `No test tells < from <= here. Add a case where the two sides are equal.`
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement** with `go/parser` (`ParseComments`) and `go/ast` only; no `go/types`.
- [ ] **Step 4: Run to see them pass.** `go test ./internal/golang/mutate/`
- [ ] **Step 5: Commit.** `feat(mutate): line-preserving Go mutants with stable IDs`

### Task 18: Coverage, baseline, canary and mutant runs

**Files:**
- Create: `internal/golang/cover.go`, `internal/golang/mutrun.go`
- Test: `internal/golang/cover_test.go`, `internal/golang/mutrun_test.go`

**Interfaces:**
- Consumes: `Workspace`, `gotool.Runner`, `mutate`.
- Produces:
```go
func ParseProfile(r io.Reader, ws *Workspace) (map[string]map[int]bool, error) // rel path -> line -> covered (true if any block with count > 0 covers it)
type MutationInput struct {
	WS        *Workspace
	Changes   evidence.ChangeSet
	Order     []string        // paths in risk order
	Prefer    map[string]bool // mutant IDs that survived last run: planned first
	MaxPerRun int
	Flags     []string
	WorkDir   string          // scratch for overlays and mutated files
	Deadline  time.Time
	Disabled  map[string]bool // operators
	Progress  func(done, total int)
}
func RunMutation(ctx context.Context, in MutationInput) (*evidence.Mutation, []evidence.FileCoverage, error)
func Classify(pkg string, events []gotool.Event, res procx.Result, stderr []byte) (evidence.MutantStatus, string, []string)
```
- Per package that owns a changed non-test `.go` file:
  1. **Baseline**: `go test -json -count=1 -vet=off -covermode=set -coverprofile=<abs> -timeout <cfg> <flags> <pkg>`. Build failure → all its lines `not_run`, reason `package does not build`. Failing top-level tests are excluded later with `-skip '^(A|B)$'` and listed in `ToolErrors`. Per-mutant timeout `T = max(5s, 4 × baseline elapsed)`; hard kill at `T + 10s`.
  2. **Coverage**: changed lines of the package's files → `FileCoverage`. Lines with candidates but no coverage produce one `no_coverage` mutant each (the line's first candidate), outside the 40 limit.
  3. **Canary**: overlay one changed file with its own bytes plus `"\n}}} trysquare canary\n"`; `Classify` must return `compile_error`, otherwise every mutant of the package is `tool_error` with `overlay not applied`.
- Selection: previous survivors first, then round-robin over files in `Order`, taking each file's covered changed lines top to bottom, until `MaxPerRun` lines.
- Each mutant: write the mutated file to `WorkDir/<id>/<basename>`, overlay JSON `{"Replace":{"<abs resolved path>":"<abs mutated path>"}}`, run `go test -json -count=1 -vet=off -failfast -timeout T -overlay=<json> <flags> [-skip …] <pkg>`. `compile_error` → try the line's next candidate (up to 3); report the last attempt. Past `Deadline` → remaining lines `not_run`, `Complete = false`.
- `Classify` on positive evidence only: `BuildFailed` → `compile_error`; `Ran` with a failing top-level test → `killed` with those tests as `KilledBy`; `TimedOut`, or killed by our hard timeout → `timeout`; `Ran` with package failure and no failing test → `killed` with `KilledBy ["(package exited with failure)"]`; `Ran`, package `pass` → `survived`; anything else → `tool_error` with the first stderr line.
- `Score` = (killed + timeout) / (killed + timeout + survived), nil when the denominator is 0. `TestsRun` = number of top-level tests that ran. `Snippet` = the full original source line.

- [ ] **Step 1: Write the failing tests:**
  - `ParseProfile` on a recorded profile with overlapping blocks (one covered, one not, on the same line → covered).
  - `Classify` table over recorded event streams for each status, including a non-JSON go-command error (`go: invalid overlay`) → `tool_error`.
  - end-to-end on a fixture module: a weak test → the `>=` mutant `survived`; a mutant that makes a loop infinite → `timeout` within 30s and no leftover process; the canary passes; a package whose baseline does not build → `not_run`.
  - a test that runs `go build` itself still classifies by its own result (documented limitation; assert the run does not error).
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./internal/golang/ -run 'Profile|Classify|Mutation'`
- [ ] **Step 5: Commit.** `feat(golang): overlay mutant runs with baseline and canary`

### Task 19: Mutation in the pipeline

**Files:**
- Modify: `internal/pipeline/pipeline.go`, `internal/report/markdown.go`
- Create: `internal/pipeline/e2e_test.go`

**Interfaces:**
- Consumes: `golang.RunMutation`, `risk.LookHereFirst` (now with `Gaps`).
- Produces: `Evidence.Mutation`, `Evidence.Coverage`; reason codes `mutants_survived`, `lines_uncovered`, `tool_errors`, `suppressions_added`, `incomplete`.
- Mutation runs on the head snapshot (or the repo with `InPlace`) after the suite stage, with `WorkDir = <store>/work/<run-id>` removed afterwards, `Deadline = start + Timeout`. Packages that are `build-failed` at head are skipped (their lines `not_run`). `Suppressions[].AddedInChange` is true when the suppression's line is in the change set. Skipped files (generated, cgo, platform-excluded, ignored by config) go to `Mutation.Skipped` and a `NotChecked` sentence.

- [ ] **Step 1: Write the failing test** `TestWeakTestThenStrongTest`:
  - base commit: `go.mod` for `example.com/weak`.
  - head (uncommitted): `bound.go` with `func InRange(x, lo, hi int) bool { return x >= lo && x <= hi }` and `bound_test.go` asserting `InRange(5,0,10)` and `!InRange(20,0,10)`.
  - run 1 → exactly one `survived` mutant, operator `ROR_BOUNDARY`, `Original ">="`, line 3; verdict `warn` with `mutants_survived`.
  - add `if !InRange(0,0,10) { t.Fatal("lower bound must be inclusive") }`; run 2 → that mutant ID `killed`.
- [ ] **Step 2: Run to see it fail.** `go test ./internal/pipeline/ -run WeakTest`
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see it pass.** Then `go run ./cmd/trysquare verify --repo <fixture copy>` shows the survivor in `report.md`.
- [ ] **Step 5: Commit.** `feat: mutation testing in verify`

---

## Milestone 4: Edited tests, Go risk rules, Stryker export

### Task 20: Edited-test detection

**Files:**
- Create: `internal/golang/testscan/testscan.go`
- Modify: `internal/pipeline/pipeline.go`
- Test: `internal/golang/testscan/testscan_test.go`

**Interfaces:**
- Produces:
```go
type TestFunc struct { Path, Name, Kind string /* test|fuzz|example|benchmark */; Line int; BodyHash string; Assertions int; Skips bool }
func Inventory(path string, src []byte) ([]TestFunc, error)
func Compare(base, head []TestFunc, testdataChanged []evidence.FileChange) []evidence.TestEdit
```
- `BodyHash`: sha256 of the body printed with `go/printer` from a parse without comments (comment-only edits do not count).
- `Assertions`: calls `X.Error/Errorf/Fatal/Fatalf/Fail/FailNow` where `X` is the test's `*testing.T`/`*testing.F`/`testing.TB` parameter; calls whose callee is `assert.*` or `require.*`; plus, once, the count inside any same-file function that takes a `*testing.T` or `testing.TB` parameter and is called from the test.
- `Skips`: calls `X.Skip/Skipf/SkipNow` on that parameter.
- `Compare`, keyed by (directory, name): base-only → `removed`; hash differs and assertions fell → `assertions-reduced`; hash differs otherwise → `body-changed`; `Skips` false at base and true at head → `skip-added` (in addition); modified or deleted files under `testdata/` → `testdata-changed`. New tests are not edits.
- Pipeline: for each changed `_test.go` and `testdata/` file, read base bytes with `ReadAt` and head bytes from the head snapshot; reason `test_edits`.

- [ ] **Step 1: Write the failing tests:** removed test; edited expectation (`want := 4` → `want := 5`) → `body-changed`; two of three `t.Errorf` deleted → `assertions-reduced` with 3 → 1; `t.Skip("flaky")` added → `skip-added`; assertions moved into a `check(t, …)` helper in the same file → `body-changed`, not `assertions-reduced`; comment-only edit → nothing; new test → nothing; changed `testdata/golden.txt` → `testdata-changed`.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement**, then wire into the pipeline.
- [ ] **Step 4: Run to see them pass.** `go test ./internal/golang/testscan/ ./internal/pipeline/`
- [ ] **Step 5: Commit.** `feat(testscan): detect edited, weakened and removed tests`

### Task 21: Go risk rules

**Files:**
- Create: `internal/golang/riskrules.go`
- Modify: `internal/pipeline/pipeline.go`
- Test: `internal/golang/riskrules_test.go`

**Interfaces:**
- Produces: `func AssessGo(path string, base, head []byte, changed []evidence.LineRange) []evidence.Finding` (base nil for an added file; non-test `.go` files only).
- Rules:

| Kind | Trigger | Level | Reason |
|---|---|---|---|
| `concurrency` | changed line has a `go` statement, channel send/receive, `select`, or a selector on `sync` / `atomic` | medium | concurrency change: races and deadlocks rarely show in tests |
| `error-check-removed` | a function present in base and head has fewer `err != nil` comparisons in head | high | an error check was removed |
| `exported-api-removed` | an exported top-level func, method, type or var in base is absent in head | high | exported API removed: callers may break |
| `exported-api-changed` | an exported func or method signature differs between base and head | medium | exported API changed |
| `dangerous-import` | import added in head of `unsafe`, `os/exec`, `syscall`, `plugin` | high | new use of `<pkg>` |
| `sensitive-import` | import added in head of `net`, `net/http`, `crypto/...`, `database/sql` | medium | new use of `<pkg>` |
| `process-exit` | changed line calls `panic`, `os.Exit` or `log.Fatal*` | medium | can stop the process |
| `file-deletion` | changed line calls `os.Remove` or `os.RemoveAll` | medium | deletes files |

- Pipeline: runs in `RiskOnly` and full mode, base bytes via `ReadAt`, head bytes from the working tree (risk-only) or head snapshot.

- [ ] **Step 1: Write the failing tests:** one table row per rule, plus a row where nothing triggers, plus an added file with `import "unsafe"` → `dangerous-import`.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./internal/golang/ -run AssessGo`; `go run ./cmd/trysquare assess --repo ../holdfast` now shows Go findings (for example `sync` use in `internal/ulid`).
- [ ] **Step 5: Commit.** `feat(golang): risk rules from Go syntax`

### Task 22: Stryker export

**Files:**
- Create: `internal/report/stryker.go`
- Modify: `internal/pipeline/pipeline.go`
- Test: `internal/report/stryker_test.go`

**Interfaces:**
- Produces: `func Stryker(e *evidence.Evidence, sources map[string][]byte) ([]byte, error)`; with `Options.Stryker`, the pipeline saves it as `mutation.json` with each mutated file's head source.
- Shape: `{"schemaVersion":"2","thresholds":{"high":80,"low":60},"projectRoot":"","files":{<path>:{"language":"go","source":<text>,"mutants":[{"id","mutatorName","replacement","location":{"start":{"line","column"},"end":{"line","column"}},"status","statusReason","killedBy","testsCompleted","duration"}]}}}`. Status: killed→`Killed`, survived→`Survived`, no_coverage→`NoCoverage`, compile_error→`CompileError`, timeout→`Timeout`, tool_error→`RuntimeError`, not_run→`Pending`, ignored→`Ignored`.

- [ ] **Step 1: Write the failing test:** export of a two-file evidence; assert every required field is present, every status is in the enum, every `location` is inside its file's source, and output without `--stryker` contains no source text anywhere in the bundle.
- [ ] **Step 2: Run to see it fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see it pass.**
- [ ] **Step 5: Commit.** `feat(report): opt-in Stryker report export`

---

## Milestone 5: Run history and trend

### Task 23: Lock, idempotency, staleness, retention, trend, `report` and `runs`

**Files:**
- Create: `internal/store/trend.go`
- Modify: `internal/store/store.go`, `internal/pipeline/pipeline.go`, `cmd/trysquare/main.go`
- Test: `internal/store/trend_test.go`, `internal/store/store_test.go`, `internal/pipeline/pipeline_test.go`

**Interfaces:**
- Produces:
```go
func (s *Store) Find(k evidence.RunKey) (*evidence.Evidence, bool)      // newest complete run with this key
func (s *Store) Previous(series, beforeID string) (*evidence.Evidence, bool) // newest run in series older than beforeID, status complete or incomplete
func (s *Store) Lock(ctx context.Context) (unlock func(), err error)    // <dir>/lock with pid and time; stale if the pid is gone or older than 2h; waits for ctx otherwise
func (s *Store) Prune(keep int) error                                    // keep newest 20 runs; delete snapshots and caches no kept run references; remove work/
func Trend(prev, cur *evidence.Evidence) *evidence.Trend
```
- The pipeline fills `Evidence.Key` (defined in Task 5) before saving.
- `Trend`: Fixed = survived before and killed/timeout now; Persisted = survived both; New = survived now, not before; Gone = survived before and absent now; Unknown = survived before and `not_run`/`tool_error` now (never counted as fixed).
- Pipeline: take the lock; after fingerprinting, return the stored evidence when `Find` hits (CLI prints it, marked `reused run <id>`); after the last stage, recompute `gitx.Fingerprint` of the repo; if it changed, `Verdict.Status = "stale"` with reason `stale` (warn) `The working tree changed during the run; results describe <fingerprint>.`; attach `Trend` from `Previous`; `Prune(20)`.
- CLI: `trysquare report [--repo DIR] [--store DIR] [--run ID|latest] [--format markdown|json]` and `trysquare runs [--repo DIR] [--store DIR]` (one line per run: id, series, verdict, status, survivors).

- [ ] **Step 1: Write the failing tests:** trend table (each bucket, and `not_run` → Unknown); lock contention (second `Lock` waits until unlock; a lock file with a dead pid is taken over); `Find` returns the earlier run for an unchanged tree; staleness (a `Progress` hook edits a file during the `tests-head` stage → `Status == "stale"`); two `verify` runs on the weak fixture with the test strengthened in between → `Trend.Survivors.Fixed` has one ID and `report.md` shows `survivors 1 → 0`; `Prune` keeps 20.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test ./...`
- [ ] **Step 5: Commit.** `feat: run history, trend, staleness and reuse`

---

## Milestone 6: MCP server

### Task 24: Background run manager

**Files:**
- Create: `internal/mcpserver/manager.go`
- Test: `internal/mcpserver/manager_test.go`

**Interfaces:**
- Consumes: `pipeline.Run`, `gitx.Open`, `gitx.Fingerprint`, `store.NewRunID`, `report.Summarize`.
- Produces:
```go
type RunFunc func(ctx context.Context, o pipeline.Options) (*evidence.Evidence, error)
type Manager struct{ /* mu, jobs by id, ids by key, base ctx */ }
func NewManager(ctx context.Context, run RunFunc) *Manager // ctx lives as long as the server
type State struct {
	RunID, Status string // running|complete|incomplete|stale|failed
	Progress *pipeline.Progress; Evidence *evidence.Evidence; Err string
}
func (m *Manager) Start(o pipeline.Options) (State, error) // computes fingerprint; same repo+base+fingerprint+NoMutation returns the existing job
func (m *Manager) Wait(ctx context.Context, id string, d time.Duration) (State, error) // returns at completion or after d
func (m *Manager) Subscribe(id string) (<-chan pipeline.Progress, func())
```
- Jobs run on the manager's context, not the tool call's: a cancelled tool call leaves the run going. Finished jobs stay in memory for 1 hour; older ones are reloaded from the store by id.

- [ ] **Step 1: Write the failing tests** with a fake `RunFunc`: start then wait returns `complete`; a second `Start` with the same key returns the same `RunID` and the fake ran once; `Wait` with 50ms on a slow job returns `running` with the latest progress; cancelling the `Wait` context does not cancel the job; an error from `RunFunc` → `failed` with `Err`.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see them pass.** `go test -race ./internal/mcpserver/`
- [ ] **Step 5: Commit.** `feat(mcpserver): background run manager`

### Task 25: MCP tools and `trysquare mcp`

**Files:**
- Create: `internal/mcpserver/server.go`, `docs/mcp.md`
- Modify: `cmd/trysquare/main.go`
- Test: `internal/mcpserver/server_test.go`, `cmd/trysquare/mcp_test.go`

**Interfaces:**
- Consumes: `Manager`, `report.Summarize`, `report.Markdown`, `store.Load`.
- Produces: `func New(version string, m *Manager, opts ...Option) *mcp.Server` with `func WithWaitCap(d time.Duration) Option` (default 50s; tests use 100ms); tools added with `mcp.AddTool`:
```go
type VerifyInput struct {
	Repo        string `json:"repo" jsonschema:"absolute path of the repository to verify"`
	Base        string `json:"base,omitempty" jsonschema:"git ref or SHA to compare with; default: merge-base with the default branch"`
	WaitSeconds int    `json:"wait_seconds,omitempty" jsonschema:"seconds to wait for completion, 0-50, default 50"`
	NoMutation  bool   `json:"no_mutation,omitempty" jsonschema:"skip mutation testing for a fast check"`
}
type GetRunInput struct {
	Repo        string `json:"repo" jsonschema:"absolute path of the repository"`
	RunID       string `json:"run_id" jsonschema:"run id from verify, or latest"`
	WaitSeconds int    `json:"wait_seconds,omitempty" jsonschema:"seconds to wait, 0-50, default 50"`
}
type GetEvidenceInput struct {
	Repo   string `json:"repo" jsonschema:"absolute path of the repository"`
	RunID  string `json:"run_id" jsonschema:"run id, or latest"`
	Format string `json:"format,omitempty" jsonschema:"markdown (default) or json"`
}
type RunOutput struct { report.Summary; Progress *pipeline.Progress `json:"progress,omitempty"` }
type EvidenceOutput struct { Format, Content string }
```
- `verify` and `get_run` return `RunOutput` (status `running` with progress until done); `get_evidence` returns the markdown or the evidence JSON. All three set `ReadOnlyHint: false` for `verify` (it writes the store) and `true` for the other two. While waiting, forward progress with `req.Session.NotifyProgress` when the request has a progress token. Wait is clamped to 50s. `repo` must be absolute and inside a git work tree, else a tool error with that message.
- Server instructions (exact): `trysquare verifies a code change in a git repository: tests vs the base commit, mutation testing of changed lines, risk, and an evidence bundle. Call verify with the repository path when you think a change is done. If the result is "running", call get_run with the run_id until it finishes. Fix newly failing tests first, then strengthen tests to kill surviving mutants, then verify again. Editing, skipping or removing existing tests is detected and reported to reviewers. Use get_evidence (markdown) for the pull request description.`
- CLI `trysquare mcp`: stdio transport, logs only to stderr, child process output never reaches stdout.
- `docs/mcp.md`: registration snippets for Claude Code (`claude mcp add --transport stdio --scope project trysquare -- trysquare mcp`), Codex (`[mcp_servers.trysquare]` with `command = "trysquare"`, `args = ["mcp"]`, `tool_timeout_sec = 60`), Gemini CLI (`mcpServers.trysquare` in `.gemini/settings.json`), Cursor (`.cursor/mcp.json`), and the agent loop.

- [ ] **Step 1: Write the failing tests** over `mcp.NewInMemoryTransports()` with a fake `RunFunc`: `ListTools` returns exactly `verify, get_run, get_evidence` with output schemas; `verify` with `wait_seconds: 0` → `running` and a `run_id`; `get_run` waits → `complete` with survivors; `wait_seconds: 500` is clamped (server built with `WithWaitCap(100*time.Millisecond)` and a fake job that takes 2s → returns `running` in under 1s); relative `repo` → tool error; `get_evidence` markdown starts with `## trysquare:`. CLI test: start `trysquare mcp` as a subprocess, send `initialize` and `tools/list` JSON-RPC lines, assert every stdout line is valid JSON.
- [ ] **Step 2: Run to see them fail.**
- [ ] **Step 3: Implement** (`go get github.com/modelcontextprotocol/go-sdk@v1.9.0`).
- [ ] **Step 4: Run to see them pass.** `go test ./internal/mcpserver/ ./cmd/trysquare/`
- [ ] **Step 5: Commit.** `feat: MCP server with verify, get_run and get_evidence`

---

## Milestone 7: GitHub Action, release, docs

### Task 26: Composite GitHub Action

**Files:**
- Create: `action.yml`, `scripts/action.sh`, `scripts/install.sh`, `examples/github-workflow.yml`, `docs/ci.md`
- Modify: `.github/workflows/ci.yml` (dogfood job)
- Test: `scripts/action_test.sh`

**Interfaces:**
- `action.yml` inputs: `version` (default `latest`; `source` builds with `go build` from the action's own checkout), `base` (default `${{ github.event.pull_request.base.sha }}`), `args` (extra verify flags), `comment` (default `true`), `fail-on-verdict` (default `true`). Outputs: `verdict`, `status`, `run-id`, `report-path`.
- Steps: install (`scripts/install.sh`: download `trysquare_<os>_<arch>.tar.gz` and `checksums.txt` from the GitHub release, verify with `sha256sum`/`shasum -a 256`, or build from source); `actions/cache/restore@v6` with key `trysquare-<head ref>-<run id>` and restore key `trysquare-<head ref>-`; `git fetch --no-tags --depth=1 origin <base>` when the base commit is missing (shallow clones); `scripts/action.sh`, which runs `trysquare verify --in-place --base <base> --summary-file "$GITHUB_STEP_SUMMARY" <args>` and writes outputs; `actions/upload-artifact@v7` of `.trysquare/runs/<run-id>`; sticky comment via `gh pr comment --edit-last` falling back to a new comment, body starting with `<!-- trysquare -->`, skipped with a summary note when the PR comes from a fork; `actions/cache/save@v6` of `.trysquare/runs`; final step exits 1 when the verdict is fail and `fail-on-verdict` is true.
- Dogfood job in `ci.yml` on `pull_request`: `uses: ./` with `version: source`.

- [ ] **Step 1: Write the failing test** `scripts/action_test.sh`: builds the binary, makes a regression fixture repo, runs `scripts/action.sh` with `GITHUB_STEP_SUMMARY`, `GITHUB_OUTPUT` set to temp files and `TRYSQUARE_BIN` set to the built binary → `GITHUB_OUTPUT` contains `verdict=fail`, the summary file contains `## trysquare: fail`, exit 0 (the action script itself does not fail; the last step does). A second case with `IS_FORK=true` writes `comment skipped: pull request from a fork` to the summary.
- [ ] **Step 2: Run to see it fail.** `bash scripts/action_test.sh`
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to see it pass.** `bash scripts/action_test.sh` prints `ok`; `actionlint` if installed (optional).
- [ ] **Step 5: Commit.** `feat: GitHub Action`

### Task 27: Release config, README and guides

**Files:**
- Create: `.goreleaser.yaml`, `README.md`, `docs/how-it-works.md`, `docs/config.md`, `examples/trysquare.yaml`, `CONTRIBUTING.md`
- Test: `internal/config/example_test.go`

**Interfaces:**
- `.goreleaser.yaml`: one build, `CGO_ENABLED=0`, `goos: [linux, darwin]`, `goarch: [amd64, arm64]`, `ldflags: -s -w -X github.com/ravistakumar/trysquare/internal/version.Version={{.Version}}`, archives named `trysquare_{{ .Os }}_{{ .Arch }}`, `checksum: name_template: checksums.txt`.
- `README.md`: what it is (the five-signal table), 60-second quickstart (`go install github.com/ravistakumar/trysquare/cmd/trysquare@latest`, `trysquare verify`), sample report, agent setup link to `docs/mcp.md`, CI link to `docs/ci.md`, what v0.1 does not do (copied from the spec's "Not in v0.1"), licence.
- `docs/how-it-works.md`: the pipeline stages, mutation operators and exclusions, statuses, how verdicts are decided, known limits (tests that shell out to `go build`, git-ignored files missing from snapshots, overlay limits, same-package coverage only).
- `docs/config.md`: every key of `trysquare.yaml` with default and an example; why config is read from the base.

- [ ] **Step 1: Write the failing test** `TestExampleConfigParses`: `config.Parse` of `examples/trysquare.yaml` succeeds and sets `fail_on.survivors: true`.
- [ ] **Step 2: Run to see it fail.**
- [ ] **Step 3: Write the files.**
- [ ] **Step 4: Verify.** `go test ./internal/config/`; cross-compile check: `for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do GOOS=${t%/*} GOARCH=${t#*/} CGO_ENABLED=0 go build -o /dev/null ./cmd/trysquare || exit 1; done`; `goreleaser check` if installed.
- [ ] **Step 5: Commit.** `docs: README, guides and release config`

---

## Final verification

- [ ] `go vet ./...` and `go test -race ./...` pass.
- [ ] `go run ./cmd/trysquare verify --repo ../holdfast --store $SCRATCH/hf-store` completes with base `none`, mutants listed for holdfast's packages, and leaves holdfast's `git status` unchanged.
- [ ] `go run ./cmd/trysquare verify` on the weak fixture shows one survivor; after strengthening the test, `survivors 1 → 0`.
- [ ] `trysquare mcp` registered in Claude Code against a scratch repo: verify → fix → verify loop works.
- [ ] `bash scripts/action_test.sh` prints `ok`.
