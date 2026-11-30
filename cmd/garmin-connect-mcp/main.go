package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BreD1810/garmin-connect-mcp/internal/mcpserver"
)

func main() {
	// stdout carries the JSON-RPC stream; all diagnostics go to stderr.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := mcpserver.NewServer().Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "garmin-connect-mcp: server error: %v\n", err)
		os.Exit(1)
	}
}
