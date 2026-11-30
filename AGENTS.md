# Garmin Connect MCP Server - Agent Documentation

## Overview

Pure Go MCP server (stdio) built on `github.com/modelcontextprotocol/go-sdk`.
Exposes two tools:
- `list_activities`: fetches recent Garmin Connect activities as a markdown table
- `get_activity_streams`: downloads a FIT activity file, decodes its record stream (including altitude, cadence, vertical oscillation, **running power**, and **ground contact time**),
  downsamples it for graphing (pace/HR/altitude/cadence/VO2), and returns a markdown summary + JSON data.

- API key from `GARMIN_API_KEY` env var, falling back to `.env` in cwd
- JWT cached in memory for 24h (Garmin token lifetime), guarded by a mutex
- stdout is the JSON-RPC channel — never print anything else there

## Project Structure

```
garmin-connect-mcp/
├── cmd/garmin-connect-mcp/
│   └── main.go               # Entry point: signal handling + server.Run
├── internal/garmin/
│   ├── client.go             # Shared HTTP client, token cache, request helpers
│   ├── activities.go         # Activity type, FetchActivities, query params
│   ├── streams.go            # ColumnSelector, stream types, FetchActivityStreams, downsampling
│   ├── fit.go                # FIT decode, record extraction, gzip/ZIP unwrapping
│   ├── render.go             # Markdown tables + formatters
│   ├── testdata/             # Captured API response used by tests
│   └── *_test.go             # Unit tests for the garmin package
├── internal/mcpserver/
│   ├── server.go             # MCP server + tool registration/handlers
│   └── server_test.go        # Integration tests (SDK in-memory transports)
├── justfile                  # run/test/build/smoke recipes
├── .env.example              # Template; copy to .env (gitignored)
├── README.md
└── AGENTS.md
```

## MCP Layer (internal/mcpserver/server.go)

- `NewServer()` — `mcp.NewServer(&mcp.Implementation{...}, &mcp.ServerOptions{...})`
  plus tool registrations for `list_activities` and `get_activity_streams`. Called
  by `main()` and tests.
- `listActivities(ctx, req, listActivitiesArgs)` — tool handler. Runs
  `args.validate()` first (strict dates), then returns the table as
  `TextContent`; any error (invalid args, missing key, Garmin failure) is
  returned as the handler's error, which the SDK turns into `isError: true`
  (tool execution error), not a protocol error.
- `getActivityStreams(ctx, req, getActivityStreamsArgs)` — tool handler.
  Calls `garmin.FetchActivityStreams` (download FIT, decode record stream,
  downsample to one row every N seconds, default 60s) and returns a markdown
  summary with JSON structured data. Errors (missing activity, auth failure,
  decode errors) are returned as tool execution errors; a file with no record
  messages yields a friendly "No record stream found" text result.
- `listActivitiesArgs.normalizedLimit()` — `limit` is optional; ≤0 → 0,
  which omits the query param so Garmin's API default of 99 applies;
  >500 → 500 (`garmin.MaxActivityLimit`).
- `listActivitiesArgs.validate()` — `startDate`/`endDate` must each parse as
  `YYYY-MM-DD` (strict, zero-padded) when present, and `startDate` must not
  be after `endDate`. Returns an error before any network call.
- `main()` (cmd/garmin-connect-mcp/main.go) — `signal.NotifyContext`
  (SIGINT/SIGTERM) → `server.Run(ctx, &mcp.StdioTransport{})`. Exits 1 only on
  unexpected errors.

Input schemas are inferred from Go structs: a field is **required** unless its
`json` tag has `omitempty`. The `jsonschema:"..."` tag sets the description.

### Tool Summaries

| Tool | Arguments | Description |
|------|-----------|-------------|
| list_activities | limit (optional), startDate, endDate | Fetch recent activities in a date range |
| get_activity_streams | activity_id (required), sample_seconds (optional), columns (optional) | Download FIT file and return downsampled record stream with vertical oscillation (VO2) data. Columns can be filtered via the `columns` argument to control which metrics appear in the output table.

## API

### Token endpoint

```http
POST https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token
Authorization: ApiKey <your-api-key>
```

Response body is the raw JWT string.

### Token caching

`getTokenWithCache(ctx)` returns a valid JWT: it reuses the cached one while
unexpired (no network call), otherwise reads the key (`.env` → env var),
fetches a fresh token, and caches it. Guarded by `tokenMu`, so concurrent tool
calls are safe. Cache is process-memory only — every new process fetches once.

### Activity endpoint

`fetchActivities(ctx, count, startDate, endDate)` — GET
`https://personal.connectapi.garmin.com/activitylist-service/activities/search/activities?limit=count&startDate=...&endDate=...`
with `Authorization: Bearer <jwt>`. `activityQueryParams(count, startDate,
endDate)` builds the query map: `count <= 0` omits `limit` entirely (Garmin's
API default is 99), and empty dates are omitted.

## Activity Table Output

`renderActivitiesTable([]Activity) string` renders a markdown table — the
tool's text result. Columns (11, including Activity ID): Activity ID | Date |
Activity | Type | Distance | Duration | Avg Pace | Avg HR | Elevation |
Aerobic TE | Anaerobic TE.

### Stream Summary Output

`renderStreamsMarkdown(*streamSummary) string` returns a markdown summary with:
- Header with activity ID
- Statistics: sample count, period, avg/max HR, avg speed, distance, altitude, cadence, VO2
- Markdown table of downsampled records (Time, HR, Cadence, Speed, Distance, Altitude, VO2)

Summary distance is the **final cumulative record reading** (FIT record
distance accumulates from activity start) — not a sum of sampled points.
Avg speed = distance ÷ elapsed seconds (`0` when elapsed is 0).

The structured JSON result contains the full `[]streamPoint` slice.

| Field | Source | Format |
|-------|--------|--------|
| Date | `startTimeLocal` | `2006-01-02 15:04`; raw string if unparseable |
| Distance | `distance` (m) | km, 2 decimals |
| Duration | `duration` (s) | `m:ss`; `h:mm:ss` when ≥ 1h (rounded) |
| Avg Pace | `averageSpeed` (m/s) | rounded `m:ss/km`; `n/a` if ≤ 0 |
| Avg HR | `averageHR` | whole number; `n/a` if 0 (no HR strap) |
| Elevation | `elevationGain` (m) | whole number + ` m` |
| Aerobic / Anaerobic TE | `aerobicTrainingEffect` / `anaerobicTrainingEffect` | 1 decimal — `0.0` is a real value ("no benefit"), never `n/a` |

### Stream Fields

| Field | Source | Format |
|-------|--------|--------|
| Timestamp | record `timestamp` (field 253, FIT epoch) | ISO8601 UTC string; record dropped if absent or `0xFFFFFFFF` |
| HeartRate | record `heart_rate` (field 3) | BPM, integer; `0` when absent or `0xFF` (no HR strap) |
| Cadence | record `cadence` (field 7) | RPM, integer; `n/a` when absent or zero |
| Speed | `enhanced_speed` (73) else `speed` (6), scale 1000 | m/s, rounded to 3 decimals; `0` when absent/invalid |
| Distance | record `distance` (field 5), scale 100, cumulative | meters, rounded to 1 decimal; `0` when absent/invalid |
| Altitude | `enhanced_altitude` (253) else `altitude` (19), scale 5 offset 500 | meters, rounded to 0 decimals; `0` when absent/invalid |
| Vertical Oscillation | record `vertical_oscillation` (field 254, scale 10) | mm, rounded to 0 decimals; `0` when absent/invalid |

### streamSummary Schema

```json
{ 
  "activity_id": int,
  "sample_seconds": int,
  "point_count": int,
  "start": "ISO8601",
  "end": "ISO8601",
  "avg_hr_bpm": float,
  "max_hr_bpm": int,
  "avg_speed_mps": float,
  "distance_m": float,
  "elevation_m": float,
  "avg_cadence_rpm": float,
  "max_cadence_rpm": int,
  "points": [
    {
      "timestamp": "ISO8601",
      "heart_rate": int,
      "cadence_rpm": int,
      "speed_mps": float,
      "distance_m": float,
      "elevation_m": float,
      "vertical_oscillation_mm": float
    }
  ]
}
```

Functions by file:

- **internal/garmin/client.go** — `getTokenWithCache(ctx)` (cached JWT, fetches
  on expiry), `getApiKeyFromFile()` (`.env` → env var),
  `makeRequest(ctx, ...)` / `makeAuthenticatedRequest(ctx, ...)` /
  `makeDownloadRequest(ctx, ...)` (POST/GET helpers on a shared `httpClient`
  with 30s timeout), `SetLogger` (package `slog` logger, discarded by default),
  `readErrorBody`/`snippet` (bounded response-body excerpts for debug logs)
- **internal/garmin/activities.go** — `FetchActivities(ctx, count, startDate,
  endDate)` (authenticated activity list fetch; `count <= 0` → no limit
  param), `activityQueryParams(count, startDate, endDate)` (query map
  builder), `Activity` type, `MaxActivityLimit`
- **internal/garmin/streams.go** — `FetchActivityStreams(ctx, activityID,
  sampleSecs)` (download + decode + downsample; returns `ErrNoRecordStream`
  when the file has no records), `downsampleRecords`, `StreamSummary`,
  `StreamPoint`, `ColumnSelector`
- **internal/garmin/fit.go** — `decodeRecords`, `extractRecord`,
  `readFitFromZip`, `decompressFIT`, `gunzip`
- **internal/garmin/render.go** — `RenderActivitiesTable([]Activity) string`
  and `RenderStreamsMarkdown(*StreamSummary, ColumnSelector) string` (header,
  separator, one row per activity/point; escapes `|` in names), plus
  `formatDuration`, `formatPace`, `formatDate`, `formatOptional` (see table
  above)

All Garmin HTTP calls take a `context.Context` so client cancellation aborts
in-flight requests.

## Build & Run

```bash
just build   # go build -o bin/garmin-connect-mcp ./cmd/garmin-connect-mcp
just run     # go run ./cmd/garmin-connect-mcp (stdio)
just test    # go test ./... (no network calls)
just lint    # golangci-lint run
just smoke   # pipe initialize + tools/list through the built binary
```

## Tool Usage Examples

### list_activities

```json
{
  "name": "list_activities",
  "arguments": {
    "startDate": "2026-01-01",
    "endDate": "2026-01-31",
    "limit": 10
  }
}
```

### get_activity_streams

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

Or omit the `columns` field entirely to get all available columns:

```json
{
  "name": "get_activity_streams",
  "arguments": {
    "activity_id": 12345678,
    "sample_seconds": 60
  }
}
```

The response contains:
- **TextContent**: Markdown summary with downsampled records table
- **Result**: JSON object (`streamSummary`) matching the schema above

## Environment Variables

| Variable | Required | Description |
|----------|----------|-------------|
| `GARMIN_API_KEY` | Yes | Personal API key (from `.env` or environment) |
| `GARMIN_LOG_LEVEL` | No | stderr `slog` level: `debug`, `info` (default), `warn`, `error` |

For MCP clients, set the key in the client's `env` block — the client's
working directory is usually not the repo, so `.env` won't be found.

## Security

- `.env` is gitignored; keep permissions at 600 and never commit it
- Never log API keys (only the first 8 chars are logged, at debug level, to stderr)
- JWT lives in process memory only — no file persistence
- stdout carries JSON-RPC only; diagnostics go to stderr

## Logging

`main()` installs a `log/slog` text handler on stderr (level from
`GARMIN_LOG_LEVEL`, default `info`) and sets it as the default logger.
`NewServer()` passes it to both `mcp.ServerOptions.Logger` and
`garmin.SetLogger`, so SDK and Garmin client diagnostics share one stream.
Request/FIT-decode details are `slog` debug messages. Failed response bodies
are read through `io.LimitReader` (512-byte snippet for debug logs only) and
kept out of returned errors. The Garmin package's logger defaults to
`slog.DiscardHandler`, so it stays quiet when used as a library.

## Error Handling

Errors wrap with `%w` and propagate out of the tool handler — the SDK reports
them as tool execution errors (`isError: true`). The server never exits on
tool failures; `main()` exits 1 only if the transport itself fails.

## Testing

`just test` runs the suite; `just lint` runs `golangci-lint run` (errcheck,
staticcheck, and the default linter set). Both must pass before committing.

- **internal/garmin/render_test.go** renders `testdata/list-activities.json` and
  asserts exact table rows, plus pace/duration edge cases and stream rendering —
  no network calls.
- **internal/mcpserver/server_test.go** connects an MCP client over
  `mcp.NewInMemoryTransports()` and asserts both `list_activities` and
  `get_activity_streams` tools are advertised; also unit-tests
  `normalizedLimit()` and `validate()` for the activity list tool.
- **internal/garmin/activities_test.go** unit-tests `activityQueryParams()`
  (notably: no `limit` param when the limit is omitted) — no network calls.
- **internal/garmin/streams_test.go** unit-tests `extractRecord()` with
  synthetic `proto.Message` fixtures (scale math, enhanced_speed preference,
  absent / invalid HR and timestamp sentinels) and `downsampleRecords()`
  (cumulative distance, avg speed, zero-elapsed guard) — no network calls.

## Troubleshooting

| Issue | Solution |
|-------|----------|
| Build errors | `go mod download` |
| Permission denied on `.env` | `cp .env.example .env && chmod 600 .env` |
| Auth errors | Verify key manually: `curl -X POST 'https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token' -H "Authorization: ApiKey your-key" -v` |
| Client shows no tools | Run `just smoke` to test the stdio handshake |

## Documentation Maintenance

Update this file when you add/rename files, change function signatures,
endpoints, build steps, or config options. Keep it terse: document behavior
and gotchas, not restatements of the code.

## Tool Description Maintenance

When updating the `get_activity_streams` tool description in
`internal/mcpserver/server.go`, ensure it includes all decoded metrics:
- heart rate, cadence (rpm), speed (m/s), distance (m), altitude (m),
  vertical oscillation (mm), running power (W), ground contact time (ms)

The tool description appears in MCP client tool lists and should be kept consistent with README.md and AGENTS.md.

