# Garmin Connect MCP Server

A [Model Context Protocol](https://modelcontextprotocol.io) server in Go that
exposes your Garmin Connect activity history to MCP clients such as Claude
Desktop and Claude Code. It authenticates with Garmin's personal API, caches
the JWT in memory, and serves two tools over stdio.

## Features

- **`list_activities`**: Lists Garmin Connect activities as a markdown table, optionally filtered by date range
- **`get_activity_streams`**: Downloads a FIT activity file, decodes its record stream (HR, speed, distance, altitude, cadence, vertical oscillation, running power, ground contact time), downsamples to one row every N seconds, and returns a markdown summary with JSON data
- Runs over stdio — the transport every local MCP client speaks by default
- Fetches a personal API token and caches it in memory for 24 hours
- Reads the API key from a `.env` file, falling back to `GARMIN_API_KEY`
- Failures (missing key, Garmin errors) surface as tool errors, never crash the server
- Diagnostics go to stderr via `log/slog`; stdout carries the JSON-RPC stream only. Set `GARMIN_LOG_LEVEL=debug` for verbose request/FIT decode logs

## Tools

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
| Activity ID | Date | Activity | Type | Distance | Duration | Avg Pace | Avg HR | Elevation | Aerobic TE | Anaerobic TE |
|---|---|---|---|---|---|---|---|---|---|---|
| 25112214606 | 2026-11-17 18:35 | Mid Sussex - Base | running | 7.97 km | 52:02 | 6:32/km | 152 | 127 m | 3.3 | 0.0 |
| 25107917307 | 2026-11-17 12:28 | Mid Sussex Walking | walking | 1.56 km | 19:58 | 12:46/km | 95 | 19 m | 0.3 | 0.0 |
| 25100478584 | 2026-11-16 17:45 | Mid Sussex - Base | running | 10.01 km | 1:03:39 | 6:22/km | 157 | 134 m | 3.5 | 0.0 |

Units are metric: km, min/km pace, metres of elevation. Missing metrics (e.g.
no heart rate strap) show as `n/a`; a training effect of `0.0` is a real value
("no benefit"), not missing data.

### `get_activity_streams`

Downloads a Garmin Connect activity file, decodes its FIT record stream, and
returns a markdown summary with JSON structured data. The tool:

- Downloads the activity from Garmin's download endpoint
- Handles ZIP-extracted FIT files automatically
- Decodes record messages (timestamp, heart rate, cadence, speed, distance, altitude, vertical oscillation, running power, ground contact time)
- Downsamples records to one row every N seconds (default 60s)
- Returns a markdown table with configurable columns and JSON data

| Argument | Type | Default | Description |
|----------|------|---------|-------------|
| `activity_id` | integer (required) | — | Garmin Connect activity ID |
| `sample_seconds` | integer | 60 | Downsample interval in seconds; values ≤ 0 use 60, values > 3600 are clamped |
| `columns` | object (optional) | all columns | Filter which columns to include. See below for available fields |

**Columns filter schema:**

```json
{
  "timestamp": true,
  "heart_rate": true,
  "cadence": false,
  "speed": true,
  "distance": true,
  "elevation": true,
  "vertical_oscillation": false,
  "running_power": false,
  "ground_contact_time": false
}
```

**Example with column selection:**

```json
{
  "name": "get_activity_streams",
  "arguments": {
    "activity_id": 12345678,
    "sample_seconds": 60,
    "columns": {
      "heart_rate": true,
      "speed": true,
      "distance": true,
      "elevation": true
    }
  }
}
```

**Example without column selection (all columns):**

```json
{
  "name": "get_activity_streams",
  "arguments": {
    "activity_id": 12345678,
    "sample_seconds": 60
  }
}
```

**Example response:**

```
## Activity 12345678 — Stream Summary

- **Samples:** 144 (one every 60s)
- **Period:** 2026-11-17T18:00:00Z → 2026-11-17T20:00:00Z
- **Avg HR:** 145 bpm | **Max HR:** 189 bpm
- **Avg Speed:** 3.45 m/s | **Distance:** 4.82 km | **Elevation:** 127 m

### Downsampled Records

| Time (UTC) | HR (bpm) | Cadence (rpm) | Speed (m/s) | Distance (m) | Altitude (m) | Vertical Oscillation (mm) | Running Power (W) | GCT (ms) |
|---|---|---|---|---|---|---|---|---|
| 2026-11-17T18:00:00Z | 142 | n/a | 3.500 | 210 | 125 | 82 | 305 | 244 |
| 2026-11-17T18:01:00Z | 148 | n/a | 3.520 | 215 | 126 | 84 | 310 | 242 |
| ... | ... | ... | ... | ... | ... | ... | ... | ... |

**Notes:**
- **Altitude**: Shows current altitude at each sample point, sourced from FIT record data
- **Data source**: Prefers enhanced altitude over regular altitude
- **Cadence**: Shows cadence in RPM when available; `n/a` indicates no cadence sensor or zero value
- **Running Power**: Shows watts for activities with power data; `n/a` when absent
- **Ground Contact Time**: Shows stance time in milliseconds for running activities; `n/a` indicates the field is not populated

The full downsampled series is also returned as structured JSON in the tool result.
```

## Prerequisites

- **Go 1.27.4+** (per `go.mod`)
- **[just](https://github.com/casey/just)** (optional, for the `just` recipes)
- **[golangci-lint](https://golangci-lint.run/)** (optional, for `just lint`)
- A Garmin Connect personal API key from [connectapi.garmin.com](https://connectapi.garmin.com/)

## Quick Start

```bash
git clone <repository-url> garmin-connect-mcp
cd garmin-connect-mcp

cp .env.example .env
# edit .env and set GARMIN_API_KEY=your-key

just build               # build to bin/garmin-connect-mcp
just test                # run tests
just lint                # run golangci-lint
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
just lint     # run golangci-lint
just build    # build bin/garmin-connect-mcp
just smoke    # pipe initialize + tools/list through the built binary
```

## Tests

```bash
go test ./...
just lint     # requires golangci-lint
```

Three kinds of tests, none making real network calls:

- Rendering/formatting tests over `testdata/list-activities.json` (a captured
  API response committed to the repo, so the tests run on a fresh clone).
- HTTP-layer tests against `httptest.Server` covering token caching, activity
  fetching, error-body redaction, and FIT download/decompression.
- An integration test that connects an MCP client to the server over the SDK's
  in-memory transports and checks the advertised tool schema.

## Project Structure

```
garmin-connect-mcp/
├── cmd/garmin-connect-mcp/
│   └── main.go               # Entry point: signal handling + server.Run
├── internal/garmin/
│   ├── client.go             # Client struct, shared transport, JWT cache, request helpers
│   ├── activities.go         # Activity type + activity list fetch
│   ├── streams.go            # FIT download, downsampling, stream types
│   ├── fit.go                # FIT decoding, gzip/ZIP handling
│   ├── render.go             # Markdown tables and formatting
│   ├── testdata/             # Captured API responses used by tests (committed)
│   └── *_test.go             # Unit tests for the garmin package
├── internal/mcpserver/
│   ├── server.go             # MCP server setup + tool registration/handlers
│   └── server_test.go        # Integration tests (in-memory transports)
├── justfile                  # just recipes with automatic .env loading
├── .env.example              # Template for .env (gitignored)
├── go.mod / go.sum
├── README.md                 # This file
└── AGENTS.md                 # Agent/developer documentation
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
- API keys and tokens are only ever logged to stderr at debug level, and the key
  is truncated to its first 8 characters
- Failed response bodies are truncated for debug logs and never included in
  returned errors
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
