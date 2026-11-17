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

	// The limit argument must exist and be optional (not in "required").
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
	if _, ok := schema.Properties["limit"]; !ok {
		t.Error("input schema has no limit property")
	}
	for _, r := range schema.Required {
		if r == "limit" {
			t.Error("limit must be optional, but it is required")
		}
	}
}

func TestNormalizedLimit(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{0, defaultActivityLimit},     // omitted
		{-1, defaultActivityLimit},    // nonsense in
		{1, 1},                        // passthrough
		{10, 10},                      // passthrough
		{maxActivityLimit, maxActivityLimit},
		{maxActivityLimit + 1, maxActivityLimit}, // clamped
	}
	for _, c := range cases {
		if got := (listActivitiesArgs{Limit: c.in}).normalizedLimit(); got != c.want {
			t.Errorf("normalizedLimit(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}
