# Garmin Connect MCP Server

A [Model Context Protocol](https://modelcontextprotocol.io) server in Go that
exposes your Garmin Connect activity history to MCP clients such as Claude
Desktop and Claude Code. It authenticates with Garmin's personal API, caches
the JWT in memory, and serves one tool over stdio.

## Features

- Single `list_activities` tool returning a GitHub-flavored markdown table
- Runs over stdio — the transport every local MCP client speaks by default
- Fetches a personal API token and caches it in memory for 24 hours
- Reads the API key from `GARMIN_API_KEY`, falling back to a `.env` file
- Failures (missing key, Garmin errors) surface as tool errors, never crash
  the server
- Diagnostics go to stderr; stdout carries the JSON-RPC stream only

## Tool

### `list_activities`

Lists your Garmin Connect activities as a markdown table, optionally filtered
by date range.

| Argument | Type | Default | Description |
|----------|------|---------|-------------|
| `limit` | integer | 99 (Garmin API default) | Maximum number of activities to return (capped at 500); omit to use the API default |
| `startDate` | string | — | Only include activities starting on or after this date (`YYYY-MM-DD`) |
| `endDate` | string | — | Only include activities starting on or before this date (`YYYY-MM-DD`) |

`startDate` must not be after `endDate`; malformed dates are rejected with a
tool error before any request is made.

```
| Date | Activity | Type | Distance | Duration | Avg Pace | Avg HR | Elevation | Aerobic TE | Anaerobic TE |
|---|---|---|---|---|---|---|---|---|---|
| 2026-11-17 18:35 | Mid Sussex - Base | running | 7.97 km | 52:02 | 6:32/km | 152 | 127 m | 3.3 | 0.0 |
| 2026-11-17 12:28 | Mid Sussex Walking | walking | 1.56 km | 19:58 | 12:46/km | 95 | 19 m | 0.3 | 0.0 |
```

Units are metric: km, min/km pace, metres of elevation. Missing metrics (e.g.
no heart rate strap) show as `n/a`; a training effect of `0.0` is a real value
("no benefit"), not missing data.

## Prerequisites

- **Go 1.27.4+** (per `go.mod`)
- **[just](https://github.com/casey/just)** (optional, for the `just` recipes)
- A Garmin Connect personal API key from [connectapi.garmin.com](https://connectapi.garmin.com/)

## Quick Start

```bash
git clone <repository-url> garmin-connect-mcp
cd garmin-connect-mcp

cp .env.example .env
# edit .env and set GARMIN_API_KEY=your-key

just build               # build to bin/garmin-connect-mcp
just test                # run tests
just smoke               # verify the stdio handshake + tools/list
```

### Registering with an MCP client

Build the binary first, then point your client at it. **Set `GARMIN_API_KEY`
in the client's `env` block** — MCP clients usually spawn the server with an
arbitrary working directory, so a `.env` file next to the repo may not be
found.

Claude Desktop (`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "garmin-connect": {
      "command": "/absolute/path/to/garmin-connect-mcp/bin/garmin-connect-mcp",
      "env": {
        "GARMIN_API_KEY": "your-key"
      }
    }
  }
}
```

Claude Code:

```bash
claude mcp add garmin-connect -e GARMIN_API_KEY=your-key -- \
  /absolute/path/to/garmin-connect-mcp/bin/garmin-connect-mcp
```

### Just recipes

```bash
just --list   # see available commands
just run      # run the MCP server on stdio (Ctrl-C to stop)
just test     # run the test suite (no network calls)
just build    # build bin/garmin-connect-mcp
just smoke    # pipe initialize + tools/list through the built binary
```

## Tests

```bash
go test ./...
```

Two kinds of tests, neither making network calls:

- Rendering/formatting tests over `samples/list-activities.json` (a captured
  API response). `samples/` is gitignored, so on a fresh clone these tests
  require you to place a captured activity-list response at that path.
- An integration test that connects an MCP client to the server over the SDK's
  in-memory transports and checks the advertised tool schema.

## Project Structure

```
garmin-connect-mcp/
├── main.go               # Entry point: signal handling + server.Run
├── server.go             # MCP server setup + list_activities tool
├── garmin.go             # Garmin HTTP client: activity fetch + request helpers
├── token.go              # API key loading + JWT fetch/cache
├── activity.go           # Activity type, formatters, markdown table
├── server_test.go        # Integration tests (in-memory transports)
├── activity_test.go      # Unit tests (table rendering/formatting)
├── garmin_test.go        # Unit tests (activity query parameter building)
├── justfile              # just recipes with automatic .env loading
├── .env.example          # Template for .env (gitignored)
├── samples/              # Captured API responses used by tests (gitignored)
├── go.mod / go.sum
├── README.md             # This file
└── AGENTS.md             # Agent/developer documentation
```

## Authentication

The server uses Garmin's **direct personal API key** flow only:

1. Reads `GARMIN_API_KEY` from a `.env` file in the working directory, or from
   the environment (preferred for MCP clients)
2. Exchanges it for a JWT at the token endpoint (cached in memory for 24h)
3. Calls the activity list endpoint with `Authorization: Bearer <jwt>`

Manual debug of step 2:

```bash
curl -X POST 'https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token' \
  -H "Authorization: ApiKey your-key" -v
```

## Security

- Never commit `.env` — it is gitignored; keep it at `chmod 600 .env`
- API keys and tokens are only ever printed to stderr, and the key is truncated
  to its first 8 characters
- The JWT lives in process memory only; nothing is persisted to disk
- stdout is the MCP protocol channel — the server never writes anything else
  there

## Troubleshooting

| Issue | Solution |
|-------|----------|
| `GARMIN_API_KEY is not set` | Set the variable in your MCP client's `env` block, or run from a directory containing `.env` |
| Server not listed / handshake fails | Run `just smoke` to verify the stdio transport; check the client's stderr logs |
| Auth errors | Verify the key with the manual `curl` above |
| Build errors | `go mod download` |
