# Using trysquare from a coding agent (MCP)

`trysquare mcp` serves three tools over stdio, so an agent can check its own
work and fix what it finds before it opens a pull request.

| Tool | What it does |
|---|---|
| `verify` | Starts a run on a repository and waits up to 50 seconds. Returns the result, or a `run_id` with `status: "running"` and the current progress. Calling it again on an unchanged tree returns the same run. |
| `get_run` | Waits up to 50 seconds more for a run (`run_id`, or `latest`) and returns its result or progress. |
| `get_evidence` | The reviewer report of a finished run as markdown (for the pull request description), or its full evidence as JSON. |

Every tool takes `repo`, the absolute path of the repository. Each call
returns within 50 seconds, under the 60-second tool timeout some clients
use; a run that takes longer keeps going in the background between calls,
even if the client cancels a call.

stdout carries only MCP messages. Test and build output is captured into
the evidence bundle, and diagnostics go to stderr.

## Register the server

Install the binary first (see the README), so `trysquare` is on `PATH`.

### Claude Code

```bash
claude mcp add --transport stdio --scope project trysquare -- trysquare mcp
```

`--scope project` writes `.mcp.json` in the repository, so everyone working
on it gets the server.

### Codex

In `~/.codex/config.toml`:

```toml
[mcp_servers.trysquare]
command = "trysquare"
args = ["mcp"]
tool_timeout_sec = 60
```

### Gemini CLI

In `.gemini/settings.json`:

```json
{
  "mcpServers": {
    "trysquare": {
      "command": "trysquare",
      "args": ["mcp"]
    }
  }
}
```

### Cursor

In `.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "trysquare": {
      "command": "trysquare",
      "args": ["mcp"]
    }
  }
}
```

## The agent loop

The server's instructions tell the agent this loop; it also works as a line
in `AGENTS.md` or `CLAUDE.md`:

1. When the change looks done, call `verify` with the repository path.
2. While the result says `running`, call `get_run` with its `run_id`.
3. Fix newly failing tests first.
4. Then strengthen tests until the surviving mutants are killed. Each
   survivor names the exact change that went unnoticed, the tests that ran,
   and a hint, for example "No test tells `<` from `<=` here."
5. Call `verify` again. The result's `trend` shows which survivors are now
   fixed, which persist and which are new.
6. When nothing is left to fix, call `get_evidence` and put the markdown in
   the pull request description.

Editing, skipping or removing existing tests to make a run pass does not
work: those edits are detected and listed for the reviewer.

A quick check without mutation testing: pass `"no_mutation": true` to
`verify`.

## Example result

```json
{
  "run_id": "run_20261205T181203Z_9b7e",
  "status": "complete",
  "verdict": "warn",
  "reasons": ["1 mutant survived on changed lines."],
  "mutants": {"killed": 4, "survived": 1},
  "survivors": [{
    "id": "m_4f2a9c", "file": "bound.go", "line": 3,
    "change": "x >= lo  ->  x > lo",
    "tests_run": "1 test in package example.com/weak",
    "hint": "No test tells >= from > here. Add a case at the boundary."
  }],
  "next": "Strengthen tests to kill the survivors, then call verify again. Editing or removing existing tests is detected and reported."
}
```
