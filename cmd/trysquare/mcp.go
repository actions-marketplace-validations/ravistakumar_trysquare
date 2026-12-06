package main

import (
	"fmt"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ravistakumar/trysquare/internal/mcpserver"
	"github.com/ravistakumar/trysquare/internal/pipeline"
	"github.com/ravistakumar/trysquare/internal/version"
)

// cmdMCP serves the MCP tools over stdin and stdout. Stdout carries only
// JSON-RPC messages: test and build output is captured by the pipeline, and
// diagnostics go to stderr.
func cmdMCP(args []string, stderr io.Writer) int {
	fs := newFlagSet("mcp", stderr)
	if err := fs.Parse(args); err != nil {
		return exitToolError
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "trysquare mcp: unexpected argument %q\n", fs.Arg(0))
		return exitToolError
	}
	ctx, cancel := signalContext()
	defer cancel()
	srv := mcpserver.New(version.String(), mcpserver.NewManager(ctx, pipeline.Run))
	if err := srv.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		return toolError(stderr, err)
	}
	return exitOK
}
