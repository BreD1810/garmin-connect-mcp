package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestListActivitiesToolRegistered connects a client to the server over the
// SDK's in-memory transports and verifies the list_activities tool is
// advertised correctly. Makes no network calls.
func TestListActivitiesToolRegistered(t *testing.T) {
	ctx := context.Background()

	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := newServer().Connect(ctx, t1, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	session, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer session.Close()

	res, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(res.Tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(res.Tools))
	}

	tool := res.Tools[0]
	if tool.Name != "list_activities" {
		t.Errorf("tool name = %q, want %q", tool.Name, "list_activities")
	}
	if tool.Description == "" {
		t.Error("tool has no description")
	}
	if tool.InputSchema == nil {
		t.Fatal("tool has no input schema")
	}

	// Every argument must be present and optional (not in "required").
	// InputSchema is `any` (typically a *jsonschema.Schema), so round-trip it
	// through JSON before inspecting.
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatalf("marshal input schema: %v", err)
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("parse input schema: %v", err)
	}
	for _, prop := range []string{"limit", "startDate", "endDate"} {
		if _, ok := schema.Properties[prop]; !ok {
			t.Errorf("input schema has no %s property", prop)
		}
	}
	for _, r := range schema.Required {
		if _, ok := schema.Properties[r]; ok {
			t.Errorf("%s must be optional, but it is required", r)
		}
	}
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
		{maxActivityLimit, maxActivityLimit},
		{maxActivityLimit + 1, maxActivityLimit}, // clamped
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
