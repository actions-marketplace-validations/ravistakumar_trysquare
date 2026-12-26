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

Install the binary first (see [install](install.md)), so `trysquare` is on `PATH`.

### Claude Code

```bash
claude mcp add --transport stdio --scope project trysquare -- trysquare mcp
```

`--scope project` writes `.mcp.json` in the repository, so everyone working
on it gets the server:

```text
$ claude mcp add --transport stdio --scope project trysquare -- trysquare mcp
Added stdio MCP server trysquare with command: trysquare mcp to project config
$ cat .mcp.json
{
  "mcpServers": {
    "trysquare": {
      "type": "stdio",
      "command": "trysquare",
      "args": [
        "mcp"
      ],
      "env": {}
    }
  }
}
```

Claude Code asks once before it starts a project's MCP servers: run
`claude` in the repository and approve `trysquare`. Until then,
`claude mcp list` shows it as `⏸ Pending approval`.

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
work: those edits are detected and listed for the reviewer. Neither does
adding a test that asserts nothing: it is reported too.

A quick check without mutation testing: pass `"no_mutation": true` to
`verify`.

## A recorded session

This is a real exchange with `trysquare mcp`, driven by a minimal client
over stdio (newline-delimited JSON-RPC), on the demo change from
[docs/usage.md](usage.md) with `fail_on.survivors` set in the base's
`trysquare.yaml`. The long tool schemas are cut where a line says `…`, and
the repository path is shown as `/path/to/app`.

```text
--> {"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "docs", "version": "0"}}}
<-- {
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "capabilities": {
      "logging": {},
      "tools": {
        "listChanged": true
      }
    },
    "instructions": "trysquare verifies a code change in a git repository: tests vs the base commit, mutation testing of changed lines, risk, and an evidence bundle. Call verify with the repository path when you think a change is done. If the result is \"running\", call get_run with the run_id until it finishes. Fix newly failing tests first, then strengthen tests to kill surviving mutants, then verify again. Editing, skipping or removing existing tests is detected and reported to reviewers. Use get_evidence (markdown) for the pull request description.",
    "protocolVersion": "2025-06-18",
    "serverInfo": {
      "name": "trysquare",
      "version": "dev"
    }
  }
}

--> {"jsonrpc": "2.0", "method": "notifications/initialized"}

--> {"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {}}
<-- … three tools: get_evidence, get_run, verify, each with its input and output schema …

--> {"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": {"name": "verify", "arguments": {"repo": "/path/to/app"}}}
<-- … "structuredContent":
    {
      "mutants": {
        "survived": 1
      },
      "next": "Strengthen tests to kill the survivors, then call verify again. Editing or removing existing tests is detected and reported.",
      "reasons": [
        "1 pre-existing test edited.",
        "1 surviving mutant on changed lines.",
        "The change is high risk and has gaps in its tests."
      ],
      "report_path": "/path/to/app/.trysquare/runs/run_20261206T055337Z_0ae9/report.md",
      "risk": "high",
      "run_id": "run_20261206T055337Z_0ae9",
      "status": "complete",
      "survivors": [
        {
          "change": "return now < expiresAt+grace -> return now <= expiresAt+grace",
          "file": "session/session.go",
          "hint": "No test tells < from <= here. Add a case where the two sides are equal.",
          "id": "m_339757f7e8d6",
          "line": 6,
          "tests_run": "2 tests in package session"
        }
      ],
      "test_changes": [
        "edited: session/session_test.go TestValid (assertions 3 → 2)",
        "added: example.com/app/session TestGrace"
      ],
      "uncovered": [],
      "verdict": "fail"
    }

--> {"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": {"name": "get_run", "arguments": {"repo": "/path/to/app", "run_id": "run_nope", "wait_seconds": 0}}}
<-- {
  "jsonrpc": "2.0",
  "id": 4,
  "result": {
    "content": [
      {
        "type": "text",
        "text": "unknown run \"run_nope\" in this repository"
      }
    ],
    "isError": true
  }
}
```

Errors (a relative or missing `repo`, a directory that is not a git
repository, an unknown run, a bad `format`) come back as tool results with
`isError: true`, and the server keeps serving.

## What has been tested

The protocol was tested end to end with a stdio client: initialize, listing
tools, every tool, waiting and polling, seven error cases, and a clean exit
when stdin closes. In Claude Code, the `claude mcp add` command
above was run and the server registered; the interactive approval and a
live agent session were not part of the test. The Codex, Gemini CLI and
Cursor snippets follow each client's documented MCP config format but have
not been tried in those clients yet. If one does not work for you, please
open an issue.
