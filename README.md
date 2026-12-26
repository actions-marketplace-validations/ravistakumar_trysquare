# trysquare

**Your coding agent says the tests pass. Would they notice if the code were wrong?** trysquare checks, and shows you whether the agent edited the tests to get there. For Go projects.

<p align="center"><a href="docs/demo.mp4"><img src="docs/demo.gif" alt="An agent says the tests pass. trysquare plants a small bug in the changed line, reruns the tests, and none fails. It compares the tests with the base commit and finds that an assertion was removed. The agent adds the missing case, and the same command shows the bug is caught." width="800"></a></p>

<p align="center"><sub>30 seconds, no sound. <a href="docs/demo.mp4">Sharper video</a>.</sub></p>

## Start

You need git and Go 1.25 or later, on Linux or macOS.

```bash
go install github.com/ravistakumar/trysquare/cmd/trysquare@latest
```

In your own Go repository, on a branch or with uncommitted changes:

```bash
trysquare verify
```

With nothing changed it says `pass` and 0 files, which means nothing was checked. If `trysquare` is not found, add `$(go env GOPATH)/bin` to your `PATH`. Prebuilt binaries:
[docs/install.md](docs/install.md).

**Slow test suite?** Each planted bug reruns its package's tests, for up to 40 bugs or about 15 minutes. For a quick
check that skips them, use `trysquare verify --no-mutation`.

To see the story from the film first, clone this repository and run `make demo`. It takes under a minute.

## What you get

An agent adds a grace period to session expiry. `go test` passes, and the changed line is 100% covered. trysquare
finds two things that green run hid: no test checks the exact moment of expiry, and the agent removed an assertion
from an existing test. In the report, a *mutant* is a planted bug, and *survived* means no test caught it.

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

When the agent adds the missing case, the report says `1 killed · 0 survived`. It still says `warn`, on purpose: a test was
edited, and a person should look at that.

## How it works

```mermaid
flowchart TD
    A[Your change] --> B[Plant one small bug<br/>in a line you changed]
    A --> C[Compare the tests<br/>with the base commit]
    B --> D[Run your tests:<br/>does any of them fail?]
    D --> E[A short report:<br/>where to look first]
    C --> E
```

- **A planted bug that no test catches** is reported with a hint about the missing test.
- **Tests that were edited, removed or skipped** are listed, so nobody weakens a test unseen.
- **It works on a copy** of your code, calls no AI model and no network, and saves its evidence under `.trysquare/`.
- **It exits 1 only for real breakage**: newly failing tests, a broken build, a crash or a timeout. The rest are
  warnings for a person to weigh, unless you [choose otherwise](docs/config.md).

trysquare is not a sandbox: run it only on code you would run `go test` on. More in
[how it works](docs/how-it-works.md).

## Let your agent check its own work

```bash
claude mcp add --transport stdio --scope project trysquare -- trysquare mcp
```

Run this in your repository; it adds a `.mcp.json` file. Then start `claude` and approve trysquare when it asks. Now
Claude Code can verify its change, strengthen the tests the report points at, and verify again before you see it.
Other agents: [docs/mcp.md](docs/mcp.md).

## Check every pull request

Add this step after checkout and Go setup:

```yaml
      - uses: ravistakumar/trysquare@v0
```

The report lands in the job summary and in one comment that stays up to date. [A whole workflow](docs/ci.md), with
the permissions it needs.

## Status

v0.1.0 is the first release. It is for Go only, on Linux and macOS, and large packages are slow. The command, the MCP
server and the Action have been checked; the MCP setup in Codex, Gemini CLI and Cursor has not.
[What was checked, and what is missing](docs/status.md).

## How this was built

trysquare is Ravi Subedi's idea: when a coding agent writes both the code and the tests, a green run says little, so
check the tests themselves. It runs on its own pull requests, and once found a real gap in its own tests.
[The decisions behind it](docs/how-it-was-built.md).

If you find a place where the tests pass and the code is wrong, please open an issue. That is the failure this tool
exists to catch.

## More

[Every command](docs/usage.md) · [Install](docs/install.md) · [Settings](docs/config.md) · [MCP](docs/mcp.md) ·
[CI](docs/ci.md) · [How it works](docs/how-it-works.md) · [Troubleshooting](docs/troubleshooting.md) ·
[Demo](examples/demo/README.md)

Contributions are welcome, from people and from coding agents: [CONTRIBUTING.md](CONTRIBUTING.md),
[AGENTS.md](AGENTS.md). [Changes](CHANGELOG.md) · [Security](SECURITY.md)

[![CI](https://github.com/ravistakumar/trysquare/actions/workflows/ci.yml/badge.svg)](https://github.com/ravistakumar/trysquare/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go 1.25+](https://img.shields.io/badge/go-1.25%2B-00ADD8.svg)](go.mod)
[![M8ven Score](https://m8ven.ai/badge/mcp/ravistakumar-trysquare-ushupa?v=75e1a113a2c8acc25f1be982670afe92)](https://m8ven.ai/mcp/ravistakumar-trysquare-ushupa?s=readme)

Apache-2.0. See [LICENSE](LICENSE).
