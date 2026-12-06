# Command-line reference

Every example on this page was run against the demo repository built by
[`examples/demo/run.sh`](../examples/demo/run.sh). The change under test is
the demo's step 1, committed on a branch `agent/grace` off `main`: a session
expiry check gains a grace period, and an existing test loses its boundary
assertion. The output is real. Long output is cut where a line says `…`.
Absolute paths are shown as `/path/to/app`. Run IDs, hashes and timings
differ from run to run.

- [Install](#install)
- [`trysquare verify`](#trysquare-verify)
- [`trysquare assess`](#trysquare-assess)
- [`trysquare runs`](#trysquare-runs)
- [`trysquare report`](#trysquare-report)
- [`trysquare mcp`](#trysquare-mcp)
- [`trysquare version`](#trysquare-version)
- [Exit codes](#exit-codes)
- [The evidence bundle](#the-evidence-bundle)
- [Reused runs](#reused-runs)

## Install

You need Go 1.25 or later and git, on Linux or macOS.

```bash
go install github.com/ravistakumar/trysquare/cmd/trysquare@latest
```

`go install` puts the binary in `$(go env GOBIN)` if that is set, otherwise
in `$(go env GOPATH)/bin` (usually `~/go/bin`); that directory must be on
your `PATH`. Prebuilt binaries for Linux and macOS on amd64 and arm64, with
checksums and build provenance, are on the
[releases page](https://github.com/ravistakumar/trysquare/releases); the
[README](../README.md#install) shows how to download and check one.

`trysquare version` reports the release, such as `v0.1.0`. A binary built
from a clone (`go install ./cmd/trysquare`) reports `dev`.

## `trysquare verify`

Verifies the change in a repository: the working tree (committed or not)
against its base commit. It runs the affected packages' tests on both sides,
mutation-tests the changed lines, assesses risk, compares with the previous
run, and writes an evidence bundle. The report goes to stdout and progress
to stderr.

```text
$ trysquare verify
## trysquare: warn, 2 places to look first
base 1a17d78 (main) → head 4323de7 · 2 files, +10 −7 · complete in 1s

| Signal | Result |
|---|---|
| Risk | high: security-sensitive area |
| Tests vs base | 1 added · 0 removed · 0 newly failing · 0 newly skipped |
| Pre-existing tests edited | 1 (TestValid: 1 assertion fewer) |
| Changed lines covered | 1 of 1 |
| Mutants on changed lines | 0 killed · 1 survived |
| Since previous run | survivors not compared: the previous run did not test mutants · risk unchanged |

### Why warn
- **warn:** 1 pre-existing test edited.
- **warn:** 1 surviving mutant on changed lines.
- **warn:** The change is high risk and has gaps in its tests.

### Look here first
1. session/session.go:4-6: security-sensitive area, exported API changed (Valid), 1 surviving mutant
2. session/session_test.go:6-16: security-sensitive area

### Surviving mutants
- session/session.go:6  `return now < expiresAt+grace` → `return now <= expiresAt+grace`
  ran 2 tests in package session; none failed
  hint: No test tells < from <= here. Add a case where the two sides are equal.

### What was verified, per file
| File | Changed lines | Covered | Mutants killed / run |
|---|---|---|---|
| session/session.go | 1 | 1 | 0 / 1 |

<details><summary>Test changes</summary>

- edited: session/session_test.go TestValid (assertions 3 → 2)
- added: example.com/app/session TestGrace

</details>
…
```

The report is markdown, so it renders in a pull request comment or a job
summary. How to read it:

| Part | Meaning |
|---|---|
| Header | `pass`, `warn` or `fail`, and how many places are listed under "Look here first". A line `reused run_…` follows when the run was not run again ([Reused runs](#reused-runs)). Then the base and head commits (`(dirty)` when there are uncommitted changes), the size of the change, the status (`complete`, `incomplete` or `stale`) and how long the run took. |
| Risk | The highest risk level among the changed files, with the top reason. |
| Tests vs base | Top-level tests compared by name between base and head. |
| Pre-existing tests edited | Tests that existed at the base whose body changed, with fewer assertions shown when that is what changed. |
| Changed lines covered | Changed non-test lines executed by at least one test of their package. |
| Mutants on changed lines | Small faults put into changed lines. **Killed**: a test failed, so the tests notice that fault. **Survived**: every test still passed. |
| Since previous run | Compared with the previous run of the same series (by default the branch). |
| Why warn / Why fail | Every reason behind the verdict. |
| Look here first | Changed regions ordered by risk and gaps. |
| Surviving mutants | The exact change no test noticed, the tests that ran, and a hint for the missing test. |

Progress lines go to stderr, so `2>/dev/null` hides them:

```text
$ trysquare verify --no-mutation
trysquare: snapshot: fingerprinting the head
trysquare: changes: resolving base
trysquare: snapshot: copying the head
trysquare: risk: assessing risk
trysquare: tests-head: finding packages
trysquare: tests-base: copying the base
trysquare: tests-base: running base tests in 1 package
trysquare: tests-head: running tests in 1 package
trysquare: report: writing the evidence bundle
## trysquare: warn, 2 places to look first
…
```

### Flags

| Flag | Default | What it does |
|---|---|---|
| `--base REF` | merge-base with the default branch | Commit to compare with: a branch, tag or SHA. |
| `--no-mutation` | off | Skip mutation testing: a fast check of tests, test edits and risk. |
| `--max-mutants N` | config `mutation.max_per_run` (40) | Run at most N mutants, spread across files by risk. |
| `--timeout D` | config `mutation.timeout` (15m) | Time limit for mutation testing, counted from the start of the run (`90s`, `5m`). Mutants not run by then are reported, and the run is marked incomplete. |
| `--json` | off | Print a JSON summary instead of the markdown report. |
| `--stryker` | off | Also write `mutation.json` in the [Stryker mutation-testing-report format](https://github.com/stryker-mutator/mutation-testing-elements). |
| `--summary-file FILE` | none | Append the report to FILE, for `$GITHUB_STEP_SUMMARY`. |
| `--series NAME` | the current branch | Name the runs compared for the trend. |
| `--store DIR` | `.trysquare` at the repository root | Where runs are stored. |
| `--repo DIR` | `.` | A directory inside the git work tree to verify. |
| `--in-place` | off | Run tests in the work tree instead of a snapshot copy. |

#### `--base`

Without `--base`, trysquare picks the base in this order:

1. the `TRYSQUARE_BASE` environment variable, if set;
2. the merge-base of `HEAD` with `origin/HEAD` (the remote's default branch);
3. the merge-base with a local `main`, then `master`;
4. `HEAD` itself, so only uncommitted changes count;
5. with no commits at all, the empty tree: everything counts as new.

Because the base is a merge-base, a feature branch is compared with the
point it forked from, not with later work on `main`. Pass `--base` (a
branch, tag or SHA) to pick another commit:

```text
$ trysquare verify --no-mutation --base HEAD~1
## trysquare: warn, 2 places to look first
base 7af9eea (HEAD\~1) → head 62c106c · 2 files, +10 −7 · complete in 1s
…
```

(`\~` is markdown escaping: the report is markdown, and a `~` could
otherwise strike text through on GitHub.)

#### `--no-mutation`

Mutation testing is the slow part. Without it you still get the test diff,
test edits and risk:

```text
$ trysquare verify --no-mutation
## trysquare: warn, 2 places to look first
base 1a17d78 (main) → head 4323de7 · 2 files, +10 −7 · complete in 1s

| Signal | Result |
|---|---|
| Risk | high: security-sensitive area |
| Tests vs base | 1 added · 0 removed · 0 newly failing · 0 newly skipped |
| Pre-existing tests edited | 1 (TestValid: 1 assertion fewer) |
| Changed lines covered | not measured |
| Mutants on changed lines | not run |

### Why warn
- **warn:** 1 pre-existing test edited.
…
<details><summary>What was not checked</summary>

- mutation testing was not run

</details>
```

#### `--max-mutants` and `--timeout`

Both bound the cost of a run. Mutants are picked in a fixed order (by risk,
with the previous run's survivors first), so the same change always gets the
same mutants. A run cut short by the time limit is `incomplete`, says what
was not run, and does not count unchecked survivors as fixed:

```text
$ trysquare verify --timeout 1ms
## trysquare: warn, 2 places to look first
base 1a17d78 (main) → head 4323de7 · 2 files, +10 −7 · incomplete in 1s

| Signal | Result |
|---|---|
…
| Mutants on changed lines | 0 killed · 0 survived · 1 not run |
| Since previous run | survivors 1 → unknown (1 not checked again) · risk unchanged |
…
<details><summary>What was not checked</summary>

- 1 mutant not run: the run reached its time limit

</details>
```

#### `--json`

A compact summary for scripts and agents. It is the same shape the MCP
`verify` tool returns:

```text
$ trysquare verify --json
{
  "run_id": "run_20261206T055514Z_63b2",
  "status": "complete",
  "verdict": "warn",
  "reasons": [
    "1 pre-existing test edited.",
    "1 surviving mutant on changed lines.",
    "The change is high risk and has gaps in its tests."
  ],
  "risk": "high",
  "mutants": {
    "survived": 1
  },
  "survivors": [
    {
      "id": "m_339757f7e8d6",
      "file": "session/session.go",
      "line": 6,
      "change": "return now < expiresAt+grace -> return now <= expiresAt+grace",
      "tests_run": "2 tests in package session",
      "hint": "No test tells < from <= here. Add a case where the two sides are equal."
    }
  ],
  "test_changes": [
    "edited: session/session_test.go TestValid (assertions 3 → 2)",
    "added: example.com/app/session TestGrace"
  ],
  "uncovered": [],
  "trend": {
    "fixed": [],
    "persisted": [],
    "new": [],
    "gone": [],
    "unknown": []
  },
  "next": "Strengthen tests to kill the survivors, then call verify again. Editing or removing existing tests is detected and reported.",
  "report_path": "/path/to/app/.trysquare/runs/run_20261206T055514Z_63b2/report.md"
}
```

The full evidence is `trysquare report --format json`.

#### `--stryker`

```text
$ trysquare verify --stryker
…
$ ls .trysquare/runs/run_20261206T055519Z_63b2/
base-tests.json
evidence.json
head-tests.json
mutation.json
report.md
```

`mutation.json` opens in Stryker's
[mutation testing elements](https://github.com/stryker-mutator/mutation-testing-elements)
HTML viewer. Unlike the rest of the bundle, it holds the full source of each
mutated file.

#### `--summary-file`

```text
$ trysquare verify --no-mutation --summary-file ../summary.md
…
$ head -3 ../summary.md
## trysquare: warn, 2 places to look first
reused run_20261206T061411Z_63b2: the tree, base commit, config and options match it, so nothing was run again
base 2cfdf9e (main) → head 22be87a · 2 files, +10 −7 · complete in 1s
```

The file is appended to, not replaced, as `$GITHUB_STEP_SUMMARY` expects.
Write it outside the repository: a file inside the working tree is part of
the change, so the next run would check it too.

#### `--series`

The trend compares each run with the previous run of its series. By default
the series is the current branch. In CI, where the checkout is detached, the
action passes the pull request's branch. Use `--series` to keep separate
histories, for example per agent session.

#### `--store`

Runs are kept in `.trysquare/` at the repository root, a directory that
ignores itself in git. The store keeps the newest 20 runs. To keep runs out
of the repository, for example when verifying a repository you do not want
to write to:

```text
$ trysquare verify --no-mutation --store ../trysquare-store
## trysquare: warn, 2 places to look first
…
$ trysquare runs --store ../trysquare-store
run_20261206T055517Z_63b2  agent/grace  warn  complete  -
```

Pass the same `--store` to `runs` and `report`.

#### `--repo`

Verify a repository other than the current directory:

```text
$ trysquare verify --no-mutation --repo app
…
## trysquare: warn, 2 places to look first
base 1a17d78 (main) → head 4323de7 · 2 files, +10 −7 · complete in 1s
…
```

#### `--in-place`

Tests and mutants normally run in a snapshot copy of the head under
`.trysquare/snapshots/`, so a test that writes relative paths does not
change your working tree, and editing files during a run cannot mix two
versions. A snapshot is not a sandbox: tests still run as you and can reach
any path you can. `--in-place` runs them
in the working tree instead. The GitHub Action uses it because a CI
checkout is disposable. Use it locally when tests need git-ignored files
(a local `.env`, generated assets), which snapshots leave out. Mutants are
applied through Go's build overlay either way, so source files are never
rewritten.

### A change that breaks a test

Newly failing tests always fail the verdict, and the exit code is 1:

```text
$ trysquare verify --no-mutation
## trysquare: fail, 1 place to look first
base 1a17d78 (main) → head 1a17d78 (dirty) · 1 file, +1 −3 · complete in 1s

| Signal | Result |
|---|---|
| Risk | high: security-sensitive area |
| Tests vs base | 0 added · 0 removed · 1 newly failing · 0 newly skipped |
| Pre-existing tests edited | 0 |
| Changed lines covered | not measured |
| Mutants on changed lines | not run |

### Why fail
- **fail:** 1 test newly failing.
…
```

New failures are run once more, to label flaky tests.

### A new test that asserts nothing

A test that only calls the code passes whatever the code returns. Here a
change adds `Discount` and a test that logs its result but checks nothing:

```go
func TestDiscount(t *testing.T) {
	got := Discount(1000, 15)
	t.Logf("Discount(1000, 15) = %d", got)
}
```

trysquare reports it as a warning, next to the mutant it let survive:

```text
$ trysquare verify
## trysquare: warn, 1 place to look first
base 42eda13 (main) → head 42eda13 (dirty) · 2 files, +13 −0 · complete in 4s
…
### Why warn
- **warn:** 1 new test asserts nothing.
- **warn:** 1 surviving mutant on changed lines.
…
<details><summary>Test changes</summary>

- asserts nothing: price/discount_test.go:5 TestDiscount
- added: example.com/shop/price TestDiscount
…
```

`evidence.json` lists them under `new_tests_without_assertions`, with path,
test name and line.

A new `Test…` function counts as asserting when it, a subtest written
inline, or a helper in the same file calls `Error`, `Errorf`, `Fatal`,
`Fatalf`, `Fail` or `FailNow` on its testing value, or calls `assert.…` or
`require.…`. A test that hands its testing value to anything else (a helper
in another file, `gomock.NewController(t)`, `t.Run` with a named function)
may assert there, so it is not reported. Fuzz tests, benchmarks and examples
are not checked. This is a warning only; no `fail_on` setting turns it into
a failure.

### A tree that changes during the run

If files change while trysquare is running, for example because an agent
keeps editing, the run is marked `stale`. Its results describe the tree as
it was when the run started:

```text
## trysquare: warn
base 859659b (main) → head 859659b (dirty) · 1 file, +1 −1 · stale in 7s
…
### Why warn
- **warn:** The working tree changed during the run; results describe sha256:31f895d2….
```

## `trysquare assess`

Risk only, without running anything. It takes about as long as `git diff`:

```text
$ trysquare assess
risk: high (base main@1a17d78, 2 files, +10 -7)
  high  session/session.go       security-sensitive area; exported API changed (Valid)
  high  session/session_test.go  security-sensitive area; test code
```

| Flag | Default | What it does |
|---|---|---|
| `--base REF` | merge-base with the default branch | Commit to compare with. |
| `--json` | off | Print the assessment as JSON. |
| `--repo DIR` | `.` | A directory inside the git work tree. |

```text
$ trysquare assess --json
{
  "level": "high",
  "files": [
    {
      "path": "session/session.go",
      "level": "high"
    },
…
  "findings": [
    {
      "kind": "security-sensitive",
      "level": "high",
      "path": "session/session.go",
      "reason": "security-sensitive area"
    },
    {
      "kind": "exported-api-changed",
      "level": "medium",
      "path": "session/session.go",
      "lines": [
        {
          "start": 5,
          "end": 5
        }
      ],
      "reason": "exported API changed (Valid)"
    },
…
```

The built-in path rules cover dependency manifests, CI config, build
config, migrations, infrastructure, security-sensitive paths (`auth`,
`session`, `crypto`, `token` and similar directory or file names),
`trysquare.yaml` itself, generated code, docs and tests. Go rules on changed
lines flag exported API changed or removed, removed error checks,
`sync`/`atomic` use, new imports of `unsafe`, `os/exec`, `syscall`,
`plugin`, `net`, `net/http`, `database/sql` and `crypto/...`, file
deletion, and `os.Exit`. Add your own path rules in [`trysquare.yaml`](config.md).

## `trysquare runs`

Lists stored runs, newest first: run ID, series, verdict, status and
survivors (`-` when mutation testing did not run).

```text
$ trysquare runs
run_20261206T055519Z_63b2  agent/grace  warn  complete  1 survivor
run_20261206T055516Z_63b2  agent/grace  warn  incomplete  0 survivors
run_20261206T055515Z_63b2  agent/grace  warn  complete  1 survivor
run_20261206T055514Z_63b2  agent/grace  warn  complete  1 survivor
run_20261206T055512Z_63b2  agent/grace  warn  complete  -
```

| Flag | Default | What it does |
|---|---|---|
| `--repo DIR` | `.` | A directory inside the git work tree. |
| `--store DIR` | `.trysquare` at the repository root | The run store. |

## `trysquare report`

Prints a stored run again: the markdown report, or the full evidence as JSON.

```text
$ trysquare report --run run_20261206T055519Z_63b2
## trysquare: warn, 2 places to look first
base 1a17d78 (main) → head 4323de7 · 2 files, +10 −7 · complete in 1s
…
$ trysquare report --format json
{
  "schema": "trysquare.evidence/v1",
  "run_id": "run_20261206T055519Z_63b2",
  "series": "agent/grace",
…
```

| Flag | Default | What it does |
|---|---|---|
| `--run ID` | `latest` | The run to print. |
| `--format F` | `markdown` | `markdown` or `json`. |
| `--repo DIR` | `.` | A directory inside the git work tree. |
| `--store DIR` | `.trysquare` at the repository root | The run store. |

## `trysquare mcp`

Serves the MCP tools `verify`, `get_run` and `get_evidence` over stdio, for
coding agents. It takes no flags. Setup for each client and a recorded
session: [docs/mcp.md](mcp.md).

## `trysquare version`

```text
$ trysquare version
trysquare dev (go1.27.0 darwin/arm64)
```

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Verdict `pass` or `warn`, or the command succeeded. |
| 1 | Verdict `fail`. |
| 2 | trysquare could not do its job: not a git repository, a bad flag, an invalid `trysquare.yaml`, an unknown run. |

```text
$ trysquare verify
trysquare: /path/to/notgit: not inside a git work tree
$ echo $?
2
```

By default only newly failing tests and a broken build make the verdict
`fail`. Survivors, edited tests, uncovered lines and risk are warnings until
the repository opts in with [`fail_on`](config.md).

## The evidence bundle

Each run writes `.trysquare/runs/<run-id>/`:

| File | Holds |
|---|---|
| `evidence.json` | Everything the run found: base, head, change set, risk, test results, test edits, every mutant with its status, the verdict and its reasons, the trend, and a sha256 for each file in the bundle. Schema `trysquare.evidence/v1`. |
| `report.md` | The markdown report. |
| `base-tests.json`, `head-tests.json` | Per-test results on each side. |
| `mutation.json` | With `--stryker` only. |

The bundle holds snippets (changed lines and each mutant), not whole files.
`base-tests.json` and `head-tests.json` also keep the last lines of output of
failing tests, so check that your tests print no secrets before you share a
bundle.

## Reused runs

trysquare fingerprints the head before it runs. When a stored run already
covers the same tree, base, config and options, it is reused instead of
running again, and stderr says so:

```text
$ trysquare verify --no-mutation --repo app
trysquare: snapshot: fingerprinting the head
trysquare: changes: resolving base
trysquare: reuse: reused run run_20261206T061302Z_63b2
## trysquare: warn, 2 places to look first
reused run_20261206T061302Z_63b2: the tree, base commit, config and options match it, so nothing was run again
base fc49a02 (main) → head 453fbc9 · 2 files, +10 −7 · complete in 1s
…
```

`--json` says the same with `"reused": true`.

With `--in-place`, as in CI, runs are never reused and cached base results
are not read: the tests under check share the directory with the store and
could have written them.

`--series`, `--in-place`, `--summary-file` and `--repo` do not count as
different options, and a reused run keeps its original series and base
label. Change a file, or delete the run from `.trysquare/runs/`, to force a
new run.
