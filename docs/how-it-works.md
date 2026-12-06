# How trysquare works

```
resolve base → snapshot → change set → risk → test edits → test-suite diff → mutation → verdict → bundle → trend
```

## Stages

| Stage | What it does |
|---|---|
| Resolve base | Uses, in order: `--base`, the `TRYSQUARE_BASE` environment variable, the merge-base with the remote default branch, with local `main` or `master`, then `HEAD`, then the empty tree. With no commits at all, everything counts as new and the report says so. |
| Config | Reads `trysquare.yaml` from the base commit ([config](config.md)). |
| Change set | `git diff --unified=0` between the base and the working tree, with settings forced so the user's git config cannot change the output. Files matching `ignore` are dropped and listed as not checked. |
| Fingerprint | A hash of the head tree: tracked, modified and untracked files, minus git-ignored ones. An unchanged fingerprint with the same base, config and options returns the stored run instead of verifying again. |
| Snapshot | Copies the head into `.trysquare/snapshots/` (and the base, when it has tests to run). Tests and mutants run there, never in the working tree; `--in-place` opts out, as the CI action does. Symlinks that leave the repository are not followed. |
| Risk | Path rules for any language (dependency manifests, CI and build config, migrations, infrastructure, generated code, security-sensitive paths, docs, tests) and Go syntax rules (below). Each finding has a kind, a level and a plain reason. |
| Test edits | Inventories test functions on both sides and reports pre-existing tests that were removed, rewritten, weakened (fewer assertions, also through same-file helpers) or newly skipped, and changed `testdata/` files. Comment-only and layout-only edits do not count. Also lists tests the change adds that assert nothing (see [usage.md](usage.md#a-new-test-that-asserts-nothing)). |
| Test-suite diff | Runs the changed packages and the packages that import them on both snapshots and compares top-level tests: added, removed, newly failing, fixed, newly skipped. New failures are rerun once to label flaky tests. Base results are cached by commit, packages, flags and Go version, except with `--in-place`. |
| Mutation | See below. |
| Verdict | `pass`, `warn` or `fail` with reasons, and a status. |
| Bundle | `.trysquare/runs/<run-id>/`: `evidence.json` (the source of truth), `report.md`, the raw suite results, and with `--stryker` `mutation.json`. Each file's sha256 is in `evidence.json`. The bundle holds snippets, never whole files, except the opt-in `mutation.json`. |
| Trend | Compares with the previous run of the same branch (`--series` names it; the action passes the pull request's branch, since its checkout is detached): survivors fixed, persisted, new, gone (the code changed) or unknown (not evaluated this time; never counted as fixed). |
| Staleness | If the working tree changed while the run was going, the result is marked `stale`: it describes the tree as it was when the run started. |

The store keeps the newest 20 runs and removes snapshots and caches no kept
run uses. One run at a time per store: a second waits for the lock.

### Go risk rules

On changed lines: concurrency (`go`, channel operations, `select`, `sync`,
`atomic`), process exit (`panic`, `os.Exit`, `log.Fatal*`), file deletion
(`os.Remove`, `os.RemoveAll`). Per file: a new import of `unsafe`,
`os/exec`, `syscall` or `plugin` (high) or of `net`, `net/http`, `crypto/...`
or `database/sql` (medium); fewer `err != nil` checks in a function; an
exported function, method, type or variable removed (unless it moved to
another changed file of the package) or its signature changed. Generated
files are left to the path rules.

## Mutation testing

1. **Coverage.** One coverage profile per affected package. A changed line
   that no test executes is reported as not covered and is not mutated.
2. **Candidates.** Changed, non-test, non-generated Go files are parsed and
   small faults are proposed on changed lines.
3. **Selection.** At most 3 candidates per line and `mutation.max_per_run`
   (40) per run, in a fixed order spread across files by risk, so results
   repeat. Survivors from the previous run go first.
4. **Checks before any mutant runs.** A deliberately broken overlay must
   fail to compile, which proves overlays are applied. A no-op run under
   the same flags must pass; it sets each mutant's timeout (4 × its time,
   at least 5 s) and finds tests that already fail.
5. **Run.** Each mutant is compiled through Go's `-overlay` and runs its
   package's tests, one at a time. Source files are never written.
6. **Classify on positive evidence only.** Killed means a test failed after
   the test binary ran. A build failure is a compile error. Anything else is
   a tool error, excluded from the counts and reported.

| Operator | Change |
|---|---|
| `ROR_BOUNDARY` | `<` ↔ `<=`, `>` ↔ `>=` |
| `ROR_NEGATE` | `==` ↔ `!=` |
| `ERR` | `return …, err` → `return …, nil` |
| `LCR` | `&&` ↔ `\|\|` |
| `UOI` | removes `!` or unary `-` |
| `AOR` | `+` ↔ `-`, `*` ↔ `/`, `%` → `*`, and their assignment and `++`/`--` forms |
| `SBR` | removes a statement (a call or an assignment) |

Not mutated: type expressions, `const` and `type` declarations, `defer` and
`go` statements, loop post statements, `make`/`len`/`cap` arguments, string
concatenation, and calls whose effect tests rarely observe (logging, test
helpers, `time.Sleep`).

`// trysquare:ignore <reason>` on a line suppresses its mutants. Suppressions
added by the change are listed for the reviewer.

### Mutant statuses

| Status | Meaning |
|---|---|
| `killed` | A test failed: the tests notice this fault. |
| `survived` | Every test passed: no test tells the fault from the original. |
| `no_coverage` | No test executes the line. |
| `compile_error` | The mutant does not build; the next candidate for the line is tried. |
| `timeout` | The tests hung; counted with killed. |
| `tool_error` | trysquare could not get a trustworthy answer. Excluded from the score. |
| `not_run` | The run's mutant limit or time limit was reached first. |
| `ignored` | Suppressed with `trysquare:ignore`. |

## Verdicts

Always `fail`: newly failing tests, a package whose build breaks, package
failures. `warn` (or `fail` when `fail_on` says so): surviving mutants,
uncovered changed lines, changed files that could not be tested (their
package does not build, or its tests fail or hang without any mutant),
packages that build on neither side, edited tests, removed or newly
skipped tests,
high risk together with test gaps, a change to `trysquare.yaml`, new
suppressions, tool errors, a stale run. Informational: flaky tests, no base,
mutation skipped, an incomplete run.

Status is `complete`, `incomplete` (a limit cut the mutation stage short)
or `stale`.

## Known limits

- **Not a sandbox.** Tests and mutants run as your user, with your files,
  network and environment. Snapshots keep honest tests off your working
  tree; they do not contain hostile ones. See
  [SECURITY.md](../SECURITY.md#trust-model).

- **Tests that build or run Go themselves** (for example with `go build` or
  `go run` from a test) do not see the overlay, so they test the original
  code, not the mutant.
- **Git-ignored files are not in snapshots.** Tests that need them (a local
  `.env`, generated assets) fail on both sides. Use `--in-place`, or make
  the tests independent of them.
- **Overlays** replace whole files at build time; code generated during the
  test run, cgo files and files excluded by build tags on this platform are
  skipped with a stated reason.
- **Coverage is per package.** A line covered only by tests in another
  package counts as not covered, and its mutants are not run.
- **Tests are selected per package**, not per test, so a large package makes
  each mutant slower.
- Linux and macOS only.
