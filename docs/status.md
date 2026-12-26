# Status

What has been checked in v0.1.0, what has not, and what it does not do yet.

## What has been checked

v0.1.0 is the first release. What has been checked:

- `go vet`, `go test -race ./...` and the action's script tests, on macOS
  and on Linux in CI.
- The demo and every example in [docs/usage.md](usage.md), run as
  written; the output shown is what they printed.
- The GitHub Action on GitHub's `ubuntu-latest` runners, on a test pull
  request: report, sticky comment edited in place on the second push,
  evidence artifact, and trend restored from the cache.
- The MCP server, through a scripted MCP client, and registration with
  `claude mcp add`.
- The release archives: built by the release workflow, checked against
  their checksums and the version they report, and installed by the
  action's tests; `go install` of a tagged version, through a local module
  proxy.

Not checked yet: pull requests from forks on real runners, and the MCP
setup in Codex, Gemini CLI and Cursor.

## Not in v0.1

- Languages other than Go (TypeScript and Python are next, behind an adapter
  interface)
- Windows
- Per-test selection and parallel mutant runs, so large packages are slow
- Tests in other packages credited for coverage
- Program-output probes and performance diffs
- A numeric risk score (levels only)
- Signed evidence bundles, SARIF, HTML report, check-run annotations (the
  release archives do have signed build provenance)
- A hosted service
