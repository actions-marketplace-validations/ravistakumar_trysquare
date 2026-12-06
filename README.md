# trysquare

[![CI](https://github.com/ravistakumar/trysquare/actions/workflows/ci.yml/badge.svg)](https://github.com/ravistakumar/trysquare/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go 1.25+](https://img.shields.io/badge/go-1.25%2B-00ADD8.svg)](go.mod)

**Coverage tells you a line ran. trysquare tells you whether the tests would
notice if it were wrong.**

trysquare checks whether a code change, often one written by a coding agent,
can be trusted, and shows its working. It runs in CI, from the command line,
or as an MCP server that an agent calls to check and fix its own work before
it opens a pull request.

## Why

Coding agents write changes faster than people can review them, and the
usual merge gates were built for human authors. A green test run and a
coverage percentage are weak evidence when the same agent wrote or edited
the tests: lines can run without any assertion pinning them down, and a
failing test can be quietly skipped or rewritten.

trysquare replaces "tests pass and coverage went up" as the trust signal with
stronger ones:

| Signal | Question it answers |
|---|---|
| Mutation testing on changed lines | Do the tests actually pin down the new code? |
| Test-suite diff against the base commit | Did tests get removed, skipped, edited, or start failing? |
| Trend against the previous run | Did the last fix help? |
| Risk by change type | Where should a human look first? |
| Evidence bundle | What was checked, what was not, and can it be re-checked? |

It makes no network calls and no LLM calls, so the same change always gets
the same result. Go is the first supported language.

## Quick start

You need Go 1.25 or later and git, on Linux or macOS.

```bash
git clone https://github.com/ravistakumar/trysquare
cd trysquare
go build -o ~/.local/bin/trysquare ./cmd/trysquare   # or any directory on your PATH
```

Once the first release is tagged, `go install
github.com/ravistakumar/trysquare/cmd/trysquare@latest` and the release
binaries will work too.

Then, in a Go repository with uncommitted or branch changes:

```bash
trysquare verify
```

trysquare compares your working tree (committed or not) with the base
commit: by default the point your branch forked from the default branch
(`--base` to choose another). Tests and mutants run in a snapshot copy,
never in your working tree. The evidence bundle goes to
`.trysquare/runs/<run-id>/`, a directory that ignores itself in git.

Exit codes: 0 for pass or warn, 1 for fail, 2 when trysquare could not do
its job. A quick check without mutation testing: `trysquare verify
--no-mutation`. Risk only, without running anything: `trysquare assess`.

## What a reviewer sees

From the quick start above, on a small change whose test misses a boundary
(`if qty >= min` with no test where `qty == min`):

```markdown
## trysquare: warn, 1 gap to look at
base 86d9286 (main) → head 86d9286 (dirty) · 2 files, +15 −0 · complete in 2s

| Signal | Result |
|---|---|
| Risk | low: test code |
| Tests vs base | 1 added · 0 removed · 0 newly failing · 0 newly skipped |
| Pre-existing tests edited | 0 |
| Changed lines covered | 3 of 3 |
| Mutants on changed lines | 1 killed · 1 survived |

### Why warn
- **warn:** 1 surviving mutant on changed lines.

### Surviving mutants
- discount.go:5  `if qty >= min {` → `if qty > min {`
  ran 1 test in package shop; none failed
  hint: No test tells \>= from \> here. Add a case where the two sides are equal.
```

Add a test case where `qty == min` and run `trysquare verify` again: the
verdict becomes `pass`, both mutants are killed, and the report adds
`Since previous run: survivors 1 → 0`.

The full report also lists where to look first, what was verified per file,
test changes, what was not checked, and the run's fingerprint.

## Use it from a coding agent

```bash
claude mcp add --transport stdio --scope project trysquare -- trysquare mcp
```

The server offers `verify`, `get_run` and `get_evidence`. Setup for Codex,
Gemini CLI and Cursor, and the verify-fix-verify loop: [docs/mcp.md](docs/mcp.md).

## Use it in CI

```yaml
- uses: ravistakumar/trysquare@v0
```

The action writes the report to the job summary, posts it as a sticky pull
request comment and uploads the evidence bundle: [docs/ci.md](docs/ci.md).

By default only newly failing tests and a broken build fail the verdict.
Survivors, edited tests and risk are warnings until a repository opts in
with `trysquare.yaml`: [docs/config.md](docs/config.md).

## Architecture

One engine sits behind three front ends: the CLI, the MCP server
(`trysquare mcp`) and the GitHub Action. A run goes through these stages:

```
resolve base → snapshot → change set → risk → test edits → test-suite diff → mutation → verdict → evidence bundle → trend
```

| Part | Where |
|---|---|
| Stage runner, progress, cancellation | `internal/pipeline` |
| Base, snapshots, diff (git) | `internal/gitx` |
| Go: suites, coverage, mutants, risk rules | `internal/golang`, `internal/golang/mutate`, `internal/golang/testscan` |
| Comparison, verdict, report (pure functions) | `internal/suitediff`, `internal/verdict`, `internal/report` |
| Run store and trend | `internal/store` |
| MCP server (the only package using the MCP SDK) | `internal/mcpserver` |

Details of every stage, the mutation operators, statuses, verdicts and known
limits: [docs/how-it-works.md](docs/how-it-works.md).

## More

- [How it works](docs/how-it-works.md): stages, mutation operators,
  statuses, verdicts, and known limits.
- `trysquare runs` lists stored runs; `trysquare report --run <id>` prints
  one again (`--format json` for the evidence).
- `--stryker` also writes `mutation.json` in the Stryker
  mutation-testing-report format, for its HTML viewer.

## Not in v0.1

- Program-output probes and performance diffs
- Per-test selection, parallel mutant runs, tests in other packages credited
  for coverage
- A 0-100 risk score (levels only)
- Signed attestations, SARIF, HTML report, check-run annotations
- TypeScript and Python support, and the adapter interface they will need
- Remote run store for the hosted service
- Windows

## Project status

v0.1, not yet released. What has and has not been checked:

- Checked: `go vet`, `go test -race ./...` and the action's script tests on
  macOS; the quick start above, run as written; every `go.sum` line compared
  with sum.golang.org.
- Not yet checked: the GitHub Action on real GitHub runners, the release
  config (`goreleaser check` and a release build), and registering the MCP
  server in each listed client. These need the public repository and a first
  release.

## Contributing

Issues and pull requests are welcome, from people and from coding agents.
See [CONTRIBUTING.md](CONTRIBUTING.md) and [AGENTS.md](AGENTS.md). Report
security problems privately as described in [SECURITY.md](SECURITY.md).
Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## Licence

Apache-2.0. See [LICENSE](LICENSE).
