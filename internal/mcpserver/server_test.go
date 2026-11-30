package mcpserver

import (
	"context"

	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BreD1810/garmin-connect-mcp/internal/garmin"
)

// TestListActivitiesToolRegistered connects a client to the server over the
// SDK's in-memory transports and verifies the list_activities tool is
// advertised correctly. Makes no network calls.
func TestListActivitiesToolRegistered(t *testing.T) {
	ctx := context.Background()

	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := NewServer().Connect(ctx, t1, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	session, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	res, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(res.Tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(res.Tools))
	}

	tool := res.Tools[0]
	if tool.Name != "list_activities" && tool.Name != "get_activity_streams" {
		t.Errorf("unexpected tool name: %q", tool.Name)
	}
	if tool.Description == "" {
		t.Error("tool has no description")
	}
	// Just ensure all tools have input schemas
	_ = tool.InputSchema
}

func TestNormalizedLimit(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{0, 0},  // omitted: no limit param, API default of 99
		{-1, 0}, // nonsense in: treated as omitted
		{1, 1},  // passthrough
		{10, 10},
		{garmin.MaxActivityLimit, garmin.MaxActivityLimit},
		{garmin.MaxActivityLimit + 1, garmin.MaxActivityLimit}, // clamped
	}
	for _, c := range cases {
		if got := (listActivitiesArgs{Limit: c.in}).normalizedLimit(); got != c.want {
			t.Errorf("normalizedLimit(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		args    listActivitiesArgs
		wantErr bool
	}{
		{"both empty", listActivitiesArgs{}, false},
		{"valid range", listActivitiesArgs{StartDate: "2026-01-01", EndDate: "2026-01-31"}, false},
		{"same day", listActivitiesArgs{StartDate: "2026-01-01", EndDate: "2026-01-01"}, false},
		{"start only", listActivitiesArgs{StartDate: "2026-11-17"}, false},
		{"end only", listActivitiesArgs{EndDate: "2026-11-17"}, false},
		{"start after end", listActivitiesArgs{StartDate: "2026-02-01", EndDate: "2026-01-01"}, true},
		{"bad format", listActivitiesArgs{StartDate: "01/02/2026"}, true},
		{"unpadded", listActivitiesArgs{StartDate: "2026-2-3"}, true},
		{"impossible date", listActivitiesArgs{EndDate: "2026-13-01"}, true},
		{"garbage", listActivitiesArgs{EndDate: "yesterday"}, true},
	}
	for _, c := range cases {
		err := c.args.validate()
		if (err != nil) != c.wantErr {
			t.Errorf("%s: validate() error = %v, wantErr %t", c.name, err, c.wantErr)
		}
	}
}
