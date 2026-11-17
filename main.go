package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultActivityLimit = 3
	maxActivityLimit     = 100
	serverVersion        = "0.1.0"
)

// listActivitiesArgs is the input schema for the list_activities tool. Limit
// is optional: omitted or non-positive means defaultActivityLimit.
type listActivitiesArgs struct {
	Limit int `json:"limit,omitempty" jsonschema:"maximum number of most recent activities to return; defaults to 3, capped at 100"`
}

func (a listActivitiesArgs) normalizedLimit() int {
	switch {
	case a.Limit <= 0:
		return defaultActivityLimit
	case a.Limit > maxActivityLimit:
		return maxActivityLimit
	default:
		return a.Limit
	}
}

// listActivities fetches the user's recent Garmin activities and returns them
// as a markdown table. Failures (missing API key, Garmin errors) surface as
// tool execution errors (isError: true), not protocol errors.
func listActivities(ctx context.Context, _ *mcp.CallToolRequest, args listActivitiesArgs) (*mcp.CallToolResult, any, error) {
	activities, err := fetchActivities(ctx, args.normalizedLimit())
	if err != nil {
		return nil, nil, err
	}
	if len(activities) == 0 {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "No recent activities found."}},
		}, nil, nil
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: renderActivitiesTable(activities)}},
	}, nil, nil
}

// newServer builds the MCP server with its single tool registered.
func newServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "garmin-connect",
		Title:   "Garmin Connect",
		Version: serverVersion,
	}, &mcp.ServerOptions{
		Instructions: "Access to the authenticated user's Garmin Connect activity history. " +
			"Use list_activities to fetch recent workouts; results are a markdown table in metric units " +
			"(km, min/km pace, metres of elevation).",
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_activities",
		Description: "List the user's most recent Garmin Connect activities as a markdown table with " +
			"date, activity name, type, distance, duration, average pace, average HR, elevation gain, " +
			"and aerobic/anaerobic training effect. Units are metric; missing values show as n/a.",
	}, listActivities)

	return server
}

func main() {
	// stdout carries the JSON-RPC stream; all diagnostics go to stderr.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := newServer().Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "garmin-connect-mcp: server error: %v\n", err)
		os.Exit(1)
	}
}
