package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BreD1810/garmin-connect-mcp/internal/mcpserver"
)

func main() {
	// stdout carries the JSON-RPC stream; all diagnostics go to stderr.
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel()}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := mcpserver.NewServer().Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		logger.Error("server error", "err", err)
		os.Exit(1)
	}
}

// logLevel maps GARMIN_LOG_LEVEL (debug, info, warn, error) to a slog level.
// It defaults to info, so verbose Garmin request diagnostics stay quiet unless
// explicitly enabled.
func logLevel() slog.Level {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("GARMIN_LOG_LEVEL"))) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
