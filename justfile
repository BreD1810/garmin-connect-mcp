# Garmin Connect MCP server
set dotenv-load

# Run the MCP server on stdio (stdout is the protocol channel; Ctrl-C to stop)
run:
    go run ./cmd/garmin-connect-mcp

# Run the test suite (no network calls)
test:
    go test ./...

# Run the linter (golangci-lint must be installed)
lint:
    golangci-lint run

# Build the server binary to bin/garmin-connect-mcp
build:
    go build -o bin/garmin-connect-mcp ./cmd/garmin-connect-mcp

# Smoke-test the stdio transport: initialize + tools/list over a pipe
smoke: build
    #!/usr/bin/env bash
    set -euo pipefail
    {
        printf '%s\n' \
            '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"just-smoke","version":"0.0.1"}}}' \
            '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
            '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
        sleep 1 # keep stdin open until responses flush
    } | ./bin/garmin-connect-mcp
