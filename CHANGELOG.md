# Changelog

All notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

First public version, planned as v0.1.0.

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
