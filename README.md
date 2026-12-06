# trysquare

[![CI](https://github.com/ravistakumar/trysquare/actions/workflows/ci.yml/badge.svg)](https://github.com/ravistakumar/trysquare/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go 1.25+](https://img.shields.io/badge/go-1.25%2B-00ADD8.svg)](go.mod)

**Your coding agent says the tests pass. trysquare checks whether those
tests would notice if the new code were wrong, and whether the agent edited
them to get there.**

<p align="center"><img src="docs/demo.gif" alt="trysquare in 30 seconds" width="800"></p>

- **What it is:** a command-line tool, an MCP server (the protocol coding
  agents such as Claude Code use to call tools) and a GitHub Action that
  checks a code change against its base commit and writes a short report,
  with the evidence behind it, for the reviewer. Go repositories first.
- **The pain it removes:** "tests pass, coverage is up" is weak evidence
  when the same agent wrote the code and the tests. A line can run without
  any test checking it, and a failing test can be quietly rewritten.
- **Why it is different:** it plants small bugs ("mutants", such as `<`
  turned into `<=`) in only the lines you changed and reruns your tests; a
  mutant no test catches "survives" and is reported with a hint about the
  missing test case. It also diffs the test suite against the base commit
  to catch edited, removed or skipped tests, and keeps the evidence. No LLM
  calls and no network calls, so the same change gets the same answer every
  time, and an agent can call it in a loop to fix its own work before you
  see it.

## See it

An agent adds a grace period to session expiry. `go test` passes, and the
changed line is 100% covered. trysquare:

```text
$ trysquare verify
## trysquare: warn, 2 places to look first
base cc99478 (main) → head cc99478 (dirty) · 2 files, +10 −7 · complete in 4s

| Signal | Result |
|---|---|
| Risk | high: security-sensitive area |
| Tests vs base | 1 added · 0 removed · 0 newly failing · 0 newly skipped |
| Pre-existing tests edited | 1 (TestValid: 1 assertion fewer) |
| Changed lines covered | 1 of 1 |
| Mutants on changed lines | 0 killed · 1 survived |

### Surviving mutants
- session/session.go:6  `return now < expiresAt+grace` → `return now <= expiresAt+grace`
  ran 2 tests in package session; none failed
  hint: No test tells < from <= here. Add a case where the two sides are equal.
…
```

Two things a green test run hid: no test checks the expiry boundary any
more, and the agent removed an assertion from an existing test. After the
agent adds the boundary case, the same command reports `1 killed · 0
survived` and `Since previous run: survivors 1 → 0`. It still says `warn`,
on purpose: an existing test was edited, and a person should look at that.
This is real output
from the [demo](examples/demo), which you can run yourself in under a
minute.

## Quick start

You need Go 1.25 or later and git, on Linux or macOS.

```bash
git clone https://github.com/ravistakumar/trysquare
cd trysquare
make demo                     # the story above, in a temporary repo
go install ./cmd/trysquare    # installs into Go's bin directory
```

If `trysquare` is then not found, add that directory to your `PATH`: it is
`$(go env GOBIN)` when that is set, otherwise `$(go env GOPATH)/bin`, for
example `export PATH="$PATH:$(go env GOPATH)/bin"`.

Then, in your own Go repository, on a branch or with uncommitted changes:

```bash
trysquare verify                 # full check, with mutation testing
trysquare verify --no-mutation   # a quick check in seconds
trysquare assess                 # risk only; runs nothing
```

trysquare compares your working tree with the base commit, by default the
point where your branch left the default branch. Tests and mutants run in a
snapshot copy, not in your working tree. That guards against accidents, not
against malice: trysquare is not a sandbox, so run it only on code you would
run `go test` on ([SECURITY.md](SECURITY.md)). The evidence is saved under
`.trysquare/runs/`, which ignores itself in git. Exit code 0 means pass or
warn, 1 means fail, 2 means trysquare could not do its job.

Every command and flag, with real output: [docs/usage.md](docs/usage.md).

## Let your agent check its own work

```bash
claude mcp add --transport stdio --scope project trysquare -- trysquare mcp
```

The agent gets three tools, `verify`, `get_run` and `get_evidence`, and a
loop: verify, strengthen the tests the report points at, verify again.
Setup for other clients and a recorded session: [docs/mcp.md](docs/mcp.md).

## Put it in CI

```yaml
      - uses: ravistakumar/trysquare@main   # @v0 once the first release is tagged
        with:
          version: source                    # build from source until then
```

The action writes the report to the job summary, keeps one sticky comment
on the pull request up to date, uploads the evidence bundle, and compares
each push with the previous one. A complete workflow and a real pull request
comment: [docs/ci.md](docs/ci.md).

By default only newly failing tests and a broken build fail the job.
Survivors, edited tests, uncovered lines and risk are warnings until a
repository opts in with `trysquare.yaml`, which is read from the base commit
so a change cannot relax its own checks: [docs/config.md](docs/config.md).

## What it checks

| Signal | Question it answers |
|---|---|
| Mutation testing on changed lines | Do the tests actually pin down the new code? |
| Test-suite diff against the base commit | Did tests get removed, skipped, edited, or start failing? |
| Trend against the previous run | Did the last fix help? |
| Risk by change type | Where should a human look first? |
| Evidence bundle | What was checked, what was not, and can it be re-checked? |

One engine sits behind the CLI, the MCP server and the GitHub Action:

```
resolve base → snapshot → change set → risk → test edits → test-suite diff → mutation → verdict → evidence bundle → trend
```

Every stage, the mutation operators, statuses, verdicts and known limits:
[docs/how-it-works.md](docs/how-it-works.md). When something goes wrong:
[docs/troubleshooting.md](docs/troubleshooting.md).

## Not in v0.1

- Languages other than Go (TypeScript and Python are next, behind an adapter
  interface)
- Windows
- Per-test selection and parallel mutant runs, so large packages are slow
- Tests in other packages credited for coverage
- Program-output probes and performance diffs
- A numeric risk score (levels only)
- Signed attestations, SARIF, HTML report, check-run annotations
- A hosted service

## Project status

v0.1, not yet released: install from source as above. What has been checked:

- `go vet`, `go test -race ./...` and the action's script tests, on macOS
  and on Linux in CI.
- The demo and every example in [docs/usage.md](docs/usage.md), run as
  written; the output shown is what they printed.
- The GitHub Action on GitHub's `ubuntu-latest` runners, on a test pull
  request: report, sticky comment edited in place on the second push,
  evidence artifact, and trend restored from the cache.
- The MCP server, through a scripted MCP client, and registration with
  `claude mcp add`.

Not checked yet: a tagged release and its binaries (`version: latest`,
`@v0`), pull requests from forks on real runners, and the MCP setup in
Codex, Gemini CLI and Cursor.

## Contributing

Issues and pull requests are welcome, from people and from coding agents.
See [CONTRIBUTING.md](CONTRIBUTING.md) and [AGENTS.md](AGENTS.md). Report
security problems privately as described in [SECURITY.md](SECURITY.md).
Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## Licence

Apache-2.0. See [LICENSE](LICENSE).
