# Changelog

All notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Changed

- The README is shorter: one sentence, the demo film with a sharper copy
  (`docs/demo.mp4`), the install and a first run. The details moved to
  pages in `docs/`.
- Release binaries are built with the newest stable Go rather than the
  oldest one `go.mod` allows; v0.1.0's binaries were built with Go 1.25.0.
- The GitHub Action's description says what it checks in plain words.

## [0.1.0] - 2026-12-06

First public version.

### Added

- `trysquare verify`: compares a change with its base commit using a
  test-suite diff (added, removed, newly failing, fixed, newly skipped and
  edited tests), mutation testing of changed Go lines, risk by change type,
  and a trend against the previous run, and writes an evidence bundle to
  `.trysquare/runs/<run-id>/`.
- `trysquare assess`: risk only, without running anything.
- `trysquare mcp`: an MCP server with `verify`, `get_run` and
  `get_evidence`, so a coding agent can check its own work.
- `trysquare runs` and `trysquare report`.
- A GitHub Action that writes the job summary, keeps one sticky pull request
  comment up to date, and uploads the evidence bundle.
- Optional `trysquare.yaml`, read from the base commit.
- Stryker-format export with `--stryker`.
- A runnable demo (`make demo`, [examples/demo](examples/demo)) and full
  usage, CI, MCP, configuration and troubleshooting docs with real output.
- `verify` warns about tests the change adds that assert nothing
  (`new_tests_without_assertions` in `evidence.json`).
- Prebuilt binaries for Linux and macOS (amd64, arm64) with SHA-256
  checksums and build provenance, built by `scripts/release.sh` and a
  tag-triggered workflow that creates a draft release.
- `go install github.com/ravistakumar/trysquare/cmd/trysquare@vX.Y.Z`
  reports that version from `trysquare version`.

### Security

- trysquare no longer trusts a run store that the repository itself
  supplies. A store whose files git tracks, or that contains a symlink
  where trysquare keeps its data, is refused, and stored run files are read
  only as regular files without following symlinks. Before this, a
  repository could make `trysquare report` and the MCP `get_evidence` tool
  return the contents of a local file, redirect trysquare's writes, or
  supply cached base test results.
- With `--in-place` (how the GitHub Action runs) stored runs and cached
  base results are never reused, and the report is rendered from the run
  just done. Tests are not given the CI runner's command-file paths or
  tokens.
- The MCP server answers about a run only in the repository it belongs to,
  and runs at most two verifications at a time.
- The action's sticky comment edits only its own bot's marked comment, and
  its `args` input is no longer glob-expanded. A `--base` that starts with
  `-` is refused.
- SECURITY.md now describes the trust model: trysquare is not a sandbox,
  and in CI a pull request controls its own job.

[Unreleased]: https://github.com/ravistakumar/trysquare/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/ravistakumar/trysquare/releases/tag/v0.1.0
