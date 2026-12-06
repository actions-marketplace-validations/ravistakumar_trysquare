# Contributing to trysquare

Thanks for helping. Issues and pull requests are welcome, whether you write
the change yourself or with a coding agent.

- Working with an AI agent? Point it at [AGENTS.md](AGENTS.md): the commands,
  layout and rules on one page.
- Found a security problem? Do not open an issue; see [SECURITY.md](SECURITY.md).
- Everyone here follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## Before you start

For anything larger than a small fix, open an issue first so we can agree on
the approach. New dependencies, new signals and changes to `evidence.json`
especially need that conversation.

## Build and test

You need Go 1.25 or later and git, on Linux or macOS.

```bash
go vet ./...
go test -race ./...
bash scripts/action_test.sh
```

`make test` runs all three, `make build` builds `./trysquare`, and
`make demo` runs the [demo](examples/demo) end to end.

Tests build throwaway git repositories in temporary directories
(`internal/testrepo`), so they need no network and touch nothing outside
them.

## Ground rules

- **Write the test first** and watch it fail before the fix.
- **No network and no LLM calls** in the binary. The same change must always
  get the same result.
- **Keep the MCP SDK inside `internal/mcpserver`.** Other packages do not
  import it.
- **Classify on positive evidence.** A mutant counts as killed only when a
  test failed after the test binary ran; anything unclear is a tool error,
  reported, never a kill or a survivor.
- **Never write to the user's working tree or `.git`** outside
  `.trysquare/` (and the working tree's own test runs with `--in-place`).
- **Changes to `evidence.json`** keep the schema version in mind: adding a
  field is fine; renaming or removing one needs a new schema version.

## Pull requests

Run `trysquare verify` on your own change before you open a pull request;
CI runs it too. Fill in the pull request template: what changed and why,
how it was checked, and anything trysquare flagged. If an agent wrote the
change, say so. Add a line to `CHANGELOG.md` under "Unreleased" when
behaviour changes.

## Releases

`scripts/release.sh vX.Y.Z` builds the release archives into `dist/`: static
binaries for Linux and macOS on amd64 and arm64, each in
`trysquare_<os>_<arch>.tar.gz` with `LICENSE` and `README.md`, plus
`checksums.txt` (SHA-256), which the GitHub Action checks. The same commit,
Go version and tar implementation give the same bytes.

Pushing a tag `vX.Y.Z` runs `.github/workflows/release.yml`. It needs a
dated `## [X.Y.Z] - YYYY-MM-DD` section in `CHANGELOG.md`, runs the tests,
builds the archives, records build provenance, and creates a **draft**
GitHub release. A maintainer reviews the draft, writes the notes and
publishes it, then moves the major tag (`v0`) to the release commit. Run
the workflow by hand for a dry run that builds and checks the archives and
publishes nothing.

## Licence

By contributing you agree that your contributions are licensed under the
Apache License 2.0.
