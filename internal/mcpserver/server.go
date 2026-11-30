// Package mcpserver registers the Garmin Connect MCP tools and adapts them to
// the MCP SDK.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BreD1810/garmin-connect-mcp/internal/garmin"
)

const (
	serverVersion = "0.1.0"
	dateLayout    = "2006-01-02"
)

// listActivitiesArgs is the input schema for the list_activities tool. All
// fields are optional: limit <= 0 means "no limit parameter" (Garmin's API
// default of 99 applies), and empty dates mean unbounded.
type listActivitiesArgs struct {
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum number of most recent activities to return, capped at 500; omit to use the Garmin API default of 99"`
	StartDate string `json:"startDate,omitempty" jsonschema:"only include activities starting on or after this date, format YYYY-MM-DD"`
	EndDate   string `json:"endDate,omitempty" jsonschema:"only include activities starting on or before this date, format YYYY-MM-DD"`
}

// normalizedLimit returns the limit to send to Garmin: 0 means omit the
// parameter entirely (API default of 99), anything above
// garmin.MaxActivityLimit is clamped.
func (a listActivitiesArgs) normalizedLimit() int {
	switch {
	case a.Limit <= 0:
		return 0
	case a.Limit > garmin.MaxActivityLimit:
		return garmin.MaxActivityLimit
	default:
		return a.Limit
	}
}

// validate rejects malformed date filters before hitting the Garmin API.
// Both dates must be YYYY-MM-DD when present, and startDate must not be
// after endDate.
func (a listActivitiesArgs) validate() error {
	var start, end time.Time
	if a.StartDate != "" {
		s, err := time.Parse(dateLayout, a.StartDate)
		if err != nil {
			return fmt.Errorf("invalid startDate %q: must be YYYY-MM-DD", a.StartDate)
		}
		start = s
	}
	if a.EndDate != "" {
		e, err := time.Parse(dateLayout, a.EndDate)
		if err != nil {
			return fmt.Errorf("invalid endDate %q: must be YYYY-MM-DD", a.EndDate)
		}
		end = e
	}
	if start.IsZero() || end.IsZero() {
		return nil
	}
	if start.After(end) {
		return fmt.Errorf("startDate %s is after endDate %s", a.StartDate, a.EndDate)
	}
	return nil
}

// listActivities fetches the user's recent Garmin activities and returns them
// as a markdown table. Failures (missing API key, Garmin errors) surface as
// tool execution errors (isError: true), not protocol errors.
func listActivities(ctx context.Context, _ *mcp.CallToolRequest, args listActivitiesArgs) (*mcp.CallToolResult, any, error) {
	if err := args.validate(); err != nil {
		return nil, nil, err
	}
	activities, err := garmin.FetchActivities(ctx, args.normalizedLimit(), args.StartDate, args.EndDate)
	if err != nil {
		return nil, nil, err
	}
	if len(activities) == 0 {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "No recent activities found."}},
		}, nil, nil
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: garmin.RenderActivitiesTable(activities)}},
	}, nil, nil
}

// getActivityStreamsArgs is the input schema for the get_activity_streams
// tool. A zero-value Columns selector means "all columns".
type getActivityStreamsArgs struct {
	ActivityID    int                   `json:"activity_id" jsonschema:"Garmin Connect activity ID"`
	SampleSeconds int                   `json:"sample_seconds,omitempty" jsonschema:"downsample every N seconds, default 60s"`
	Columns       garmin.ColumnSelector `json:"columns,omitempty" jsonschema:"filter output columns; omit to include all: timestamp, heart_rate, cadence, speed, distance, elevation, vertical_oscillation, running_power, ground_contact_time"`
}

// getActivityStreams downloads an activity's FIT file, decodes and downsamples
// its record stream, and returns a markdown summary plus the structured data.
func getActivityStreams(ctx context.Context, _ *mcp.CallToolRequest, args getActivityStreamsArgs) (*mcp.CallToolResult, any, error) {
	summary, err := garmin.FetchActivityStreams(ctx, args.ActivityID, args.SampleSeconds)
	if errors.Is(err, garmin.ErrNoRecordStream) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("No record stream found for activity %d.", args.ActivityID)}},
		}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: garmin.RenderStreamsMarkdown(summary, args.Columns)}},
	}, summary, nil
}

// NewServer builds the MCP server with both Garmin tools registered. It uses
// the process-wide slog logger for both SDK and Garmin client diagnostics;
// main configures that logger to write to stderr.
func NewServer() *mcp.Server {
	logger := slog.Default()
	garmin.SetLogger(logger)

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "garmin-connect",
		Title:   "Garmin Connect",
		Version: serverVersion,
	}, &mcp.ServerOptions{
		Logger: logger,
		Instructions: "Access to the authenticated user's Garmin Connect activity history. " +
			"Use list_activities to fetch recent workouts, optionally filtered by date range; " +
			"results are a markdown table in metric units " +
			"(km, min/km pace, metres of elevation).",
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_activities",
		Description: "List the user's Garmin Connect activities as a markdown table with " +
			"date, activity name, type, distance, duration, average pace, average HR, elevation gain, " +
			"and aerobic/anaerobic training effect. Optionally filter by startDate/endDate " +
			"(YYYY-MM-DD) and set limit (capped at 500); omitting limit returns Garmin's default " +
			"of 99. Units are metric; missing values show as n/a.",
	}, listActivities)

	mcp.AddTool(server, &mcp.Tool{
		Name: "get_activity_streams",
		Description: "Download a Garmin activity by ID and decode its record stream into downsampled " +
			"time-series data for graphing pace and heart rate. Returns a markdown table with configurable columns: " +
			"timestamp, heart rate, cadence (rpm), speed (m/s), distance (m), altitude (m), vertical oscillation (mm), running power " +
			"and ground contact time (ms). Optionally filter columns via the 'columns' argument. Results are returned both as text and structured JSON.",
	}, getActivityStreams)

	return server
}
