# AGENTS.md

Instructions for AI coding agents (and a quick orientation for humans)
working on trysquare. [CONTRIBUTING.md](CONTRIBUTING.md) has the same rules
in more words.

## What this is

A Go CLI that checks whether a code change can be trusted: a test-suite diff
against the base commit, mutation testing of changed lines, risk by change
type, and an evidence bundle. It also runs as an MCP server and a GitHub
Action. The binary makes **no network calls and no LLM calls**.

## Commands

Run all three before you say a change is done; all must pass.

```bash
go vet ./...
go test -race ./...
bash scripts/action_test.sh   # only needed if action.yml or scripts/ changed, but cheap
```

Requires Go 1.25+ (see `go.mod`) and git, on Linux or macOS. Tests need no
network: they build throwaway git repositories in temp directories with
`internal/testrepo`.

## Layout

| Path | Holds |
|---|---|
| `cmd/trysquare` | CLI: `verify`, `assess`, `mcp`, `runs`, `report`, `version` |
| `internal/pipeline` | Runs the stages in order; progress and cancellation |
| `internal/gitx` | Base resolution, snapshots, fingerprint, diff |
| `internal/golang` | Go suite runs, coverage, mutant runs, Go risk rules |
| `internal/golang/mutate` | Mutation operators and line-preserving apply (pure) |
| `internal/golang/testscan` | Test inventory: body hashes, assertions, skips |
| `internal/gotool`, `internal/procx` | Running `go`, parsing `go test -json`, process-group control |
| `internal/suitediff`, `internal/verdict`, `internal/report` | Pure comparison, decision and rendering |
| `internal/risk`, `internal/config`, `internal/store`, `internal/evidence` | Risk rules, `trysquare.yaml`, run store and trend, evidence types |
| `internal/mcpserver` | The only package that imports the MCP SDK |
| `action.yml`, `scripts/` | The GitHub Action and its shell steps |
| `docs/` | User docs; `docs/superpowers/` holds the original design and build plan |

## Rules

1. **Test first.** Write the failing test, run it, see it fail for the right
   reason, then fix. Table tests; failure messages say `got X, want Y`. No
   testify.
2. **No network, no LLM calls, no new dependencies** without an issue
   agreeing to it first.
3. **Keep the MCP SDK inside `internal/mcpserver`.**
4. **Never write to the user's working tree or `.git`** outside `.trysquare/`.
5. **Classify on positive evidence.** A mutant is killed only when a test
   failed after the test binary ran; anything unclear is a tool error.
6. **`evidence.json` is a public schema.** Adding a field is fine; renaming or
   removing one needs a schema version bump.
7. **Do not edit or delete existing tests to make a change pass.** If a test
   is wrong, say why in the pull request. trysquare reports edited tests, and
   so will review.
8. Shell scripts must run under macOS's `/bin/bash` 3.2.

## Check your own change with trysquare

```bash
go run ./cmd/trysquare verify --no-mutation   # quick
go run ./cmd/trysquare verify                 # with mutation testing
```

Or register it as an MCP server and call `verify` after each fix:
see [docs/mcp.md](docs/mcp.md). Explain any surviving mutant you leave in the
pull request description.
