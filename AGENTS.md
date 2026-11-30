# Garmin Connect MCP Server

Pure Go MCP server over stdio, built on `github.com/modelcontextprotocol/go-sdk`.
Exposes two tools: `list_activities` (markdown table) and
`get_activity_streams` (FIT record stream as markdown + JSON).

- Auth: reads `.env` in the working directory first, then `GARMIN_API_KEY`
- JWT cached in process memory for 24h, guarded by `tokenMu`
- stdout is the JSON-RPC channel; all diagnostics go to stderr

## Project Structure

```
cmd/garmin-connect-mcp/main.go   # signal handling, slog setup, server.Run
internal/garmin/
  client.go                      # Client struct, shared transport, JWT cache, request helpers
  activities.go                  # Activity type, FetchActivities, query params
  streams.go                     # StreamSummary/StreamPoint, ColumnSelector, downsample
  fit.go                         # FIT decode, record extraction, gzip/ZIP unwrap
  render.go                      # Markdown tables + formatters
  testdata/                      # captured API response used by tests
internal/mcpserver/
  server.go                      # tool registration, handlers, input schemas
  server_test.go                 # in-memory transport integration tests
justfile / .env.example / README.md / AGENTS.md
```

## Tools

| Tool | Arguments | Notes |
|------|-----------|-------|
| `list_activities` | all optional: `limit`, `startDate`, `endDate` | `limit` ≤ 0 omits the param (Garmin default 99); values above `MaxActivityLimit` (500) clamp. Dates must be `YYYY-MM-DD`; `startDate` may not be after `endDate`. |
| `get_activity_streams` | `activity_id` (required), `sample_seconds`, `columns` | Downloads the FIT file, decodes records, and downsamples. `sample_seconds` defaults to 60 and is silently capped at 3600. Omit `columns` (zero value) for all columns. A file with no record messages returns "No record stream found", not an error. |

`columns` keys: `timestamp`, `heart_rate`, `cadence`, `speed`, `distance`,
`elevation`, `vertical_oscillation`, `running_power`, `ground_contact_time`.

Input schemas are inferred from the Go structs: a field is required unless its
`json` tag has `omitempty`, and `jsonschema:"..."` is the description. The tool
descriptions in `server.go` are the authoritative text MCP clients see.

## Garmin API

- Token: `POST https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token`
  with `Authorization: ApiKey <key>`; the response body is the raw JWT.
- Activities: `GET .../activitylist-service/activities/search/activities`
  with `Authorization: Bearer <jwt>`.
- Download: `GET .../download-service/files/activity/<id>` with a browser-like
  User-Agent. The payload may be raw FIT, gzip, or a ZIP containing `.fit`.

`getTokenWithCache` reuses the token while unexpired and only hits the network
on expiry (the mutex is held across the fetch). The cache is memory-only, so
each process fetches once.

## Output Formats

### `list_activities`

Markdown table, 11 columns: Activity ID, Date, Activity, Type, Distance,
Duration, Avg Pace, Avg HR, Elevation, Aerobic TE, Anaerobic TE.

| Field | Source | Format |
|-------|--------|--------|
| Date | `startTimeLocal` | `2006-01-02 15:04`; raw string if unparseable |
| Distance | `distance` (m) | km, 2 decimals |
| Duration | `duration` (s) | `m:ss`; `h:mm:ss` when ≥ 1h (rounded) |
| Avg Pace | `averageSpeed` (m/s) | `m:ss/km`; `n/a` if ≤ 0 |
| Avg HR | `averageHR` | whole number; `n/a` if 0 (no strap) |
| Elevation | `elevationGain` (m) | whole number + ` m` |
| Aerobic / Anaerobic TE | `aerobicTrainingEffect` / `anaerobicTrainingEffect` | 1 decimal; `0.0` is a real value, never `n/a` |

### `get_activity_streams`

Markdown summary (samples, period, avg/max HR, avg speed, distance, elevation,
plus cadence/power/GCT stats only when present), a downsampled table, and the
full `StreamSummary` as structured JSON.

Table columns in order: Time (UTC), HR (bpm), Cadence (rpm), Speed (m/s),
Distance (m), Altitude (m), Vertical Oscillation (mm), Running Power (W),
GCT (ms). A zero-value `ColumnSelector` enables every column.

| Metric | FIT source | JSON | Table | Missing data |
|--------|-----------|------|-------|--------------|
| Timestamp | record timestamp | ISO8601 UTC | ISO8601 | record dropped |
| Heart rate | `heart_rate` | `heart_rate` int | int | `0` |
| Cadence | `cadence` (uint8 rpm) | `cadence_rpm` int | int | `n/a` |
| Speed | `enhanced_speed`, else `speed` | `speed_mps`, 3dp | 3dp | `0` |
| Distance | `distance` (cumulative) | `distance_m`, 1dp | whole m | `0` |
| Elevation | `enhanced_altitude`, else `altitude` | `elevation_m`, 1dp | whole m | `0` |
| Vertical oscillation | `vertical_oscillation` (mm) | `vertical_oscillation_mm`, 1dp | whole mm | `0` |
| Running power | `power` (W) | `running_power_watts` int | int | `n/a` |
| Ground contact time | `stance_time` (ms) | `ground_contact_time_ms`, 1dp | whole ms | `n/a` |

`mesgdef.Record` owns field numbers, scales, and invalid sentinels — don't
duplicate them. Gotcha: cadence and running power are separate fields, but
devices populate only the one that fits the sport (`Cadence` uint8 rpm for
cycling, `Power` uint16 W for running).

Summary semantics:

- Distance is the **final cumulative record value**, not a sum of samples.
- Avg speed = distance ÷ elapsed; `0` when elapsed is 0.
- Avg HR averages every sampled point; avg cadence, power, and GCT average
  **non-zero points only**, so a missing sensor does not drag the average down.

## Config

| Variable | Required | Description |
|----------|----------|-------------|
| `GARMIN_API_KEY` | yes | personal API key; a `.env` file in cwd is checked first |
| `GARMIN_LOG_LEVEL` | no | `debug`, `info` (default), `warn`, `error` |

For MCP clients, set the key in the client's `env` block: clients usually spawn
the server outside the repo, so `.env` won't be found.

## Build, Test, Lint

```bash
just build   # go build -o bin/garmin-connect-mcp ./cmd/garmin-connect-mcp
just run     # go run ./cmd/garmin-connect-mcp (stdio)
just test    # go test ./... (no network)
just lint    # golangci-lint run (default linters)
just smoke   # initialize + tools/list through the built binary
```

## Operational Notes

- Errors wrap with `%w` and surface as tool execution errors (`isError: true`),
  never protocol errors. `main()` exits 1 only on a non-cancellation transport
  failure; SIGINT/SIGTERM shut down cleanly.
- `main()` installs a `log/slog` text handler on stderr; `NewServer` passes it
  to both the SDK and the Garmin client. `GARMIN_LOG_LEVEL` controls verbosity.
- Failed response bodies are read through `io.LimitReader` (512 bytes) and kept
  out of returned errors. API keys are never logged in full (first 8 chars at
  debug only), and the JWT is never persisted.
- `.env` is gitignored; keep it at `chmod 600` and never commit it.

## Testing

- `internal/garmin/render_test.go` — exact activity-table rows from
  `testdata/list-activities.json`, pace/duration edge cases, and stream
  rendering.
- `internal/garmin/activities_test.go` — `activityQueryParams` (no `limit`
  param when omitted).
- `internal/garmin/streams_test.go` — `extractRecord` (scale math, enhanced
  field preference, invalid sentinels) and `downsampleRecords` (cumulative
  distance, avg speed, cadence, power, GCT, zero-elapsed guard), plus column
  filtering.
- `internal/garmin/client_test.go` — `httptest.Server` tests for token caching,
  authenticated activity fetches, error-body redaction, and FIT download with
  transport-level gzip.
- `internal/mcpserver/server_test.go` — an in-memory transport advertises two
  tools; unit tests for `normalizedLimit` and `validate`.

## Maintenance

Keep this file terse: behavior and gotchas, not restatements of code. When you
add or rename a metric, update the field table above **and** the
`get_activity_streams` description in `server.go` (it must list heart rate,
cadence, speed, distance, altitude, vertical oscillation, running power, and
ground contact time).
