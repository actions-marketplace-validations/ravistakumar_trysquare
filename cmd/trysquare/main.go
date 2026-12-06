// Command trysquare verifies a code change in a git repository: tests against
// the base commit, mutation testing of the changed lines, risk by change type,
// and an evidence bundle for reviewers. It runs as a CLI, as an MCP server for
// coding agents, and inside CI.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/ravistakumar/trysquare/internal/version"
)

const usage = `usage: trysquare <command> [flags]

commands:
  verify    verify the change in a repository and write an evidence bundle
  assess    report risk by change type, without running tests
  mcp       serve the MCP tools on stdin and stdout
  report    print the report of a stored run
  runs      list stored runs
  version   print the version
`

// Exit codes.
const (
	exitOK        = 0 // pass or warn
	exitFail      = 1 // verdict fail
	exitToolError = 2 // trysquare could not do its job
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitToolError
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "trysquare %s (%s %s/%s)\n", version.String(), runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return exitOK
	case "verify":
		return cmdVerify(args[1:], stdout, stderr)
	case "assess":
		return cmdAssess(args[1:], stdout, stderr)
	case "mcp":
		return cmdMCP(args[1:], stderr)
	case "report":
		return cmdReport(args[1:], stdout, stderr)
	case "runs":
		return cmdRuns(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return exitOK
	default:
		fmt.Fprintf(stderr, "trysquare: unknown command %q\n\n%s", args[0], usage)
		return exitToolError
	}
}
