# trysquare: a verification engine for agent-written code

## Context

Coding agents produce changes faster than people can review them, and the usual signals are weak for agent work. Tests pass because the agent wrote or edited them, and coverage only shows that lines ran. On ImpossibleBench, leading models cheated on roughly half of the impossible tasks, often by editing the tests. In a study of 4,882 agent PRs, 64.8% had no changed line executed by any existing test.

trysquare measures whether an agent-written change can be trusted, and shows its working. It makes no LLM calls, so the same change always gets the same result.

| Signal | Question it answers |
|---|---|
| Mutation testing on changed lines | Do the tests actually pin down the new code? |
| Test-suite diff against the base commit | Did tests get removed, skipped, edited, or start failing? |
| Trend against the previous run | Did the last fix help? |
| Risk by change type | Where should a human look first? |
| Evidence bundle | What was checked, what was not, and can it be re-checked? |

One engine sits behind a CLI, an MCP server (so an agent can check and fix its own work before opening a PR) and a GitHub Action. The core is open source; a hosted service later sells reliability and enterprise reporting.

**Landscape, checked 2026-12-05:** no existing tool covers all of this. At least four single-language projects wrap a mutation tool and expose it over MCP (Python and JS/TS). None is Go-first, and none pairs risk scoring with a commit-tied evidence bundle.

## Decisions

**Yours**

| Decision | Choice |
|---|---|
| Name | trysquare |
| First natively supported language | Go |
| Mutation testing | Our own native engine, not a wrapper around gremlins |
| Behavioral diff in v1 | Test-suite diff vs base, plus run-over-run trend |

**Two refinements since you chose "own the engine"**, both from the design check:

- **Tests are selected per package, not per test, in v0.1.** A mutant runs the tests of its own package and the report lists them. Per-test selection is a speed-up for slow packages and comes next.
- **Limits are fixed counts, not a stopwatch.** One mutant per changed line and 40 per run, in a fixed order, so results are repeatable. A time limit remains as a safety net and marks the run incomplete.

**Mine, for you to correct**

| Call | Reason |
|---|---|
| Tests and mutants run in a snapshot copy, not in your working tree. `--in-place` opts out, and the CI action uses it | Mutated code can do real damage where it runs. A snapshot also stays fixed while an agent keeps editing, and treats base and head alike. Cost: tests that need git-ignored files fail on both sides |
| The bundle holds snippets (changed lines and each mutant), never whole files. A Stryker-format export with full source is opt-in | Keeps artifacts safe to share and suits a hosted service later |
| The rules come from the base: config is read from the base commit, and config edits or new suppressions in a change are reported | Otherwise a change could switch off its own checks |
| Written in Go 1.25+, one static binary. Dependencies: the official MCP SDK (confined to one package) and one YAML library | Matches holdfast; easy to drop into CI and agent setups |
| Apache-2.0, new repository, module `github.com/ravistakumar/trysquare` | Same licence as holdfast; published under the maintainer's GitHub account |
| Advisory by default: fail only on newly failing tests or a broken build | Survivors, edited tests and risk are warnings until a team opts into thresholds |
| The binary never uses the network; the action posts the PR comment with `gh` | Nothing to trust beyond git and the Go toolchain |
| Linux and macOS in v0.1 | Windows changes process control and paths |
| Local commits only; nothing is pushed or published | Creating the GitHub org and the first push are yours to do when ready |

## Approaches considered

| Approach | Trade-off | Outcome |
|---|---|---|
| Own the mutation engine | Largest single piece of v1. Controls what agents and reviewers see: the exact mutant, the tests that ran and still passed, stable IDs to track a survivor across runs | **Picked** |
| Orchestrate gremlins | Far less code. Its JSON lacks the mutant text and the tests involved, the needed features are merged but unreleased, users install two tools, and it is the crowded corner | Not picked |
| Fork gremlins | Proven engine, but a permanent merge burden for code that would be reshaped anyway | Dropped |
| LLM-written mutants | Smarter mutants, but not repeatable and costs money per run | Dropped |

## How it works

```
resolve base → snapshot → change set → risk → test-suite diff → mutation → verdict → evidence bundle → trend
```

| Stage | What it does |
|---|---|
| Resolve base | Tries, in order: the flag, the CI base SHA, the remote default branch, local `main`/`master`, `HEAD`, then the empty tree. With no base (holdfast today: no commits) everything counts as new and the evidence says so |
| Snapshot | Exports the base commit and the head (tracked files plus uncommitted and untracked ones, minus git-ignored) to a cache directory. Records a fingerprint of the head. Never writes to `.git` |
| Change set | `git diff --unified=0` with settings forced, so user git config cannot change the output |
| Risk | Path rules for any language (dependency manifests, CI config, migrations, infra, generated code, security-sensitive paths) plus Go syntax rules on changed lines (concurrency, error checks removed, exported API changed, new `unsafe`, `os/exec`, network, crypto, SQL, file deletion). Each finding has a kind, a level and a plain reason. Teams can add path rules |
| Test-suite diff | Runs the changed packages and the packages that import them, on both snapshots. Compares top-level tests: added, removed, newly failing, fixed, newly skipped. New failures are rerun once to label flaky ones. Base results are cached by commit |
| Edited tests | Flags any pre-existing test whose body changed or disappeared, changed `testdata/`, and new skips. Assertion counts are supporting detail |
| Mutation | Described below |
| Verdict | `pass`, `warn` or `fail` with reasons, plus a status of `complete` or `incomplete`. Exit code 0 for pass and warn, 1 for fail, 2 for a tool error |
| Evidence bundle | Written to `.trysquare/runs/<run-id>/`, a folder that ignores itself in git. `evidence.json` is the source of truth; `report.md` is the reviewer summary; every file's sha256 is recorded |
| Trend | Compares with the previous run on the same branch: survivors fixed, persisted or new (by stable ID), risk change, test changes |

### Mutation

1. **Coverage.** One coverage profile per affected package. A changed line no test executes is reported as not covered and is not mutated.
2. **Candidates.** Parse changed non-test Go files and propose small faults on changed lines:
   - flipped comparisons and boundaries
   - swapped `&&` and `||`
   - swapped arithmetic
   - removed negation
   - removed statements
   - a swallowed `err`

   Logging, metrics and similar noise are skipped. Generated, cgo and platform-excluded files are skipped with a stated reason.
3. **Selection.** One mutant per changed line, 40 per run, spread across files by risk. Survivors from the previous run go first. If a mutant does not compile, the next candidate for that line is tried, up to three.
4. **Checks before any mutant runs, per package.** A deliberately broken overlay must fail to build, which proves overlays are being applied. A no-op run under the same flags must pass, which sets the timeout and finds tests that already fail.
5. **Run.** Each mutant is compiled through Go's build overlay and run against its package's tests, one at a time.
6. **Classify on positive evidence only.** Killed means a test failed after the test binary ran. A build failure is a compile error. Anything else is a tool error, excluded from the counts and reported loudly.

A line can carry `// trysquare:ignore <reason>` to suppress its mutants. Suppressions added in a change are listed for the reviewer.

### What a reviewer sees (`report.md`, also the PR comment and job summary)

```
## trysquare: warn, 2 gaps to look at
base 3f2a1c9 → head 9b7e4d2 · 6 files, +142 −37 · complete in 1m48s

| Signal                   | Result                                                  |
|--------------------------|---------------------------------------------------------|
| Risk                     | high: security-sensitive path, error check removed      |
| Tests vs base            | 4 added · 0 removed · 0 newly failing · 1 newly skipped |
| Pre-existing tests edited| 1 (TestRefund: 2 assertions fewer)                      |
| Changed lines covered    | 88 of 97                                                |
| Mutants on changed lines | 19 killed · 2 survived · 1 not covered · 3 not run      |
| Since previous run       | survivors 5 → 2 · risk unchanged                        |

### Look here first
1. auth/session.go:41-58: security-sensitive, 2 surviving mutants
2. store/wal.go:120-131: error check removed, not covered by any test

### Surviving mutants
- auth/session.go:47  `expiry < now` → `expiry <= now`
  ran 14 tests in package auth; none failed

### What was verified, per file
| File            | Changed lines | Covered | Mutants killed / run |
| auth/session.go | 31            | 29      | 6 / 8                |

(folded) Test changes · What was not checked · bundle digest sha256:…
```

### What an agent sees (MCP, three tools)

| Tool | Purpose |
|---|---|
| `verify` | Start a run on a repo. Waits up to 50 s, then returns the result or a run ID with progress. Starting the same tree twice returns the same run |
| `get_run` | Poll or wait for a run |
| `get_evidence` | The reviewer summary as markdown for the PR body, or the JSON |

Start-then-poll keeps every call under the 60-second tool timeout that Codex defaults to. Results are bounded: the top 10 survivors, with counts for the rest.

```json
{
  "run_id": "run_20261205T181203Z_9b7e",
  "status": "complete",
  "verdict": "warn",
  "reasons": ["2 surviving mutants on changed lines", "1 test newly skipped"],
  "mutants": {"killed": 19, "survived": 2, "no_coverage": 1, "not_run": 3},
  "survivors": [{
    "id": "m_4f2a9c", "file": "auth/session.go", "line": 47,
    "change": "expiry < now  ->  expiry <= now",
    "tests_run": "14 tests in package auth",
    "hint": "No test tells < from <= here. Add a case where expiry equals now."
  }],
  "trend": {"survivors": {"fixed": 3, "persisted": 2, "new": 0}},
  "next": "Strengthen tests to kill the survivors, then call verify again. Editing or removing existing tests is detected and reported."
}
```

## Repository layout

A new repository; no other project is touched.

| Path | Holds |
|---|---|
| `cmd/trysquare` | CLI: `verify`, `assess`, `mcp`, `report`, `runs`, `version` |
| `internal/gotool` | Runs `go` with the right directory and environment; parses `go test -json`; classifies outcomes |
| `internal/gitx` | Base resolution, snapshots, fingerprint, diff |
| `internal/evidence` | Shared types and the `evidence.json` schema |
| `internal/risk` | Path rules, levels, "look here first" |
| `internal/golang` | Package discovery, suite runs, mutant runs, Go risk rules |
| `internal/golang/mutate` | Candidates, safe replacements, line-preserving apply, hints (pure functions) |
| `internal/golang/testscan` | Test inventory: body hashes, assertion counts, skips |
| `internal/suitediff`, `internal/verdict`, `internal/report` | Pure comparison, decision and rendering |
| `internal/store` | Run directory, lock, retention, trend |
| `internal/pipeline` | Runs the stages; progress and cancellation |
| `internal/mcpserver` | The only package that imports the MCP SDK |
| `internal/config` | Optional `trysquare.yaml`, unknown keys rejected |
| `internal/testrepo` | Test helper that builds fixture git repos in temp dirs |
| `action.yml`, `.goreleaser.yaml`, `.github/workflows` | Composite action, release config, CI |

**The three files everything else depends on**

- `internal/gotool/events.go`: event parser and outcome classification
- `internal/golang/mutate/mutate.go`: candidates and line-preserving apply
- `internal/gitx/base.go`: base resolution, fingerprint, snapshot

Reference while building: `cmd/go/internal/test/test.go` and `cmd/internal/test2json/test2json.go` under the local Go source tree.

## Build order

Every milestone is built test-first and ends with something runnable.

| # | Milestone | Tests written first | Done when |
|---|---|---|---|
| 0 | Exec spine: repo, licence, module, `gotool`, `testrepo` | Recorded event streams (pass, fail, skip, subtests, build failure, old-toolchain text, timeout, unknown action); process-group kill | `trysquare version` runs; `go test ./...` passes |
| 1 | Change set, evidence types, path risk | No commits, no remote, rename, untracked, deletion, path with spaces, hostile git config | `trysquare assess --json` works on a fixture and on holdfast |
| 2 | Snapshots, suite diff, verdict, report | Added, removed, newly failing, fixed, skipped; base or head not building; panic; timeout; flaky; deleted package | `trysquare verify --no-mutation` exits 1 on a regression fixture |
| 3 | Mutation | Operator tables; line count kept; output parses; ID stable under unrelated edits; classification table; broken-overlay check; a mutant that loops forever | A deliberately weak test yields a known survivor; strengthening it kills the mutant |
| 4 | Edited tests, Go risk rules, Stryker export | Helper extraction not flagged; edited expectation and added skip flagged; export validates against the schema | The weakened-test fixture is flagged |
| 5 | Store and trend | Fixed, persisted, new; not-run never counts as fixed; stale lock recovery; retention | Two runs report "1 survivor fixed" |
| 6 | MCP server | Over the SDK's in-memory transport: start, poll, done; wait capped; same tree returns same run; client cancel leaves the run alive; only JSON on stdout | The verify-fix-verify loop works from Claude Code against a scratch repo |
| 7 | GitHub Action, release config, README and guides | Local dry run of the action steps, including the fork-PR path | Release config builds all targets |

## Verification

- `go vet ./...` and `go test ./...` in the new repo.
- End-to-end test: a fixture repo with a weak test, then a strengthened one, checked through the CLI.
- Manual run against holdfast with `--store` pointed outside it. holdfast has no commits yet, so this exercises the no-base path.
- MCP: in-memory transport tests, plus a live session from Claude Code against a scratch repo.
- The GitHub Action can only be fully verified on a first push, which is not part of this plan.
- Build note: in this sandbox Go's default build and module caches are not writable, so builds point `GOCACHE` and `GOMODCACHE` at the temp directory. Fetching the two dependencies needs `proxy.golang.org`.

## Not in v0.1

- Program-output probes and performance diffs
- Per-test selection, parallel mutant runs, tests in other packages credited for coverage
- A 0-100 risk score (levels only)
- Signed attestations, SARIF, HTML report, check-run annotations
- TypeScript and Python support, and the adapter interface they will need
- Remote run store for the hosted service
- Windows

## After approval

1. Create the repo and commit the scaffold.
2. Commit this design as `docs/superpowers/specs/2026-12-05-trysquare-design.md`.
3. Write the task-level plan, then build the milestones in order with local commits on a work branch.
