# Garmin Connect MCP Server - Agent Documentation

## Overview

Pure Go MCP server (stdio) built on `github.com/modelcontextprotocol/go-sdk`.
Exposes one tool, `list_activities`, which fetches the caller's recent Garmin
Connect activities and returns them as a markdown table.

- API key from `GARMIN_API_KEY` env var, falling back to `.env` in cwd
- JWT cached in memory for 24h (Garmin token lifetime), guarded by a mutex
- stdout is the JSON-RPC channel — never print anything else there

## Project Structure

```
garmin-connect-mcp/
├── main.go               # Entry point: signal handling + server.Run
├── server.go             # MCP server + list_activities tool registration
├── garmin.go             # Garmin HTTP client: fetch + request helpers
├── token.go              # API key loading + JWT fetch/cache
├── activity.go           # Activity type, formatters, markdown table
├── server_test.go        # Integration tests (SDK in-memory transports)
├── activity_test.go      # Unit tests (table rendering/formatting)
├── garmin_test.go        # Unit tests (query parameter building)
├── justfile              # run/test/build/smoke recipes
├── .env.example          # Template; copy to .env (gitignored)
├── README.md
└── AGENTS.md
```

## MCP Layer (server.go)

- `newServer()` — `mcp.NewServer(&mcp.Implementation{...}, &mcp.ServerOptions{...})`
  plus `mcp.AddTool` for `list_activities`. Called by `main()` and tests.
- `listActivities(ctx, req, listActivitiesArgs)` — tool handler. Runs
  `args.validate()` first (strict dates), then returns the table as
  `TextContent`; any error (invalid args, missing key, Garmin failure) is
  returned as the handler's error, which the SDK turns into `isError: true`
  (tool execution error), not a protocol error.
- `listActivitiesArgs.normalizedLimit()` — `limit` is optional; ≤0 → 0,
  which omits the query param so Garmin's API default of 99 applies;
  >500 → 500 (`maxActivityLimit`).
- `listActivitiesArgs.validate()` — `startDate`/`endDate` must each parse as
  `YYYY-MM-DD` (strict, zero-padded) when present, and `startDate` must not
  be after `endDate`. Returns an error before any network call.
- `main()` (main.go) — `signal.NotifyContext` (SIGINT/SIGTERM) → `server.Run(ctx,
  &mcp.StdioTransport{})`. Exits 1 only on unexpected errors.

Input schemas are inferred from Go structs: a field is **required** unless its
`json` tag has `omitempty`. The `jsonschema:"..."` tag sets the description.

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
tool's text result. Columns: Date | Activity | Type | Distance | Duration |
Avg Pace | Avg HR | Elevation | Aerobic TE | Anaerobic TE.

| Field | Source | Format |
|-------|--------|--------|
| Date | `startTimeLocal` | `2006-01-02 15:04`; raw string if unparseable |
| Distance | `distance` (m) | km, 2 decimals |
| Duration | `duration` (s) | `m:ss`; `h:mm:ss` when ≥ 1h (rounded) |
| Avg Pace | `averageSpeed` (m/s) | rounded `m:ss/km`; `n/a` if ≤ 0 |
| Avg HR | `averageHR` | whole number; `n/a` if 0 (no HR strap) |
| Elevation | `elevationGain` (m) | whole number + ` m` |
| Aerobic / Anaerobic TE | `aerobicTrainingEffect` / `anaerobicTrainingEffect` | 1 decimal — `0.0` is a real value ("no benefit"), never `n/a` |

Functions by file:

- **token.go** — `getTokenWithCache(ctx)` (cached JWT, fetches on expiry),
  `getApiKeyFromFile()` (`.env` → env var)
- **garmin.go** — `fetchActivities(ctx, count, startDate, endDate)`
  (authenticated activity list fetch; `count <= 0` → no limit param),
  `activityQueryParams(count, startDate, endDate)` (query map builder),
  `makeRequest(ctx, ...)` / `makeAuthenticatedRequest(ctx, ...)`
  (POST/GET helpers on a shared `httpClient` with 30s timeout)
- **activity.go** — `renderActivitiesTable([]Activity) string` (header,
  separator, one row per activity; escapes `|` in names), plus
  `formatDuration`, `formatPace`, `formatDate`, `formatOptional` (see table
  above)

All Garmin HTTP calls take a `context.Context` so client cancellation aborts
in-flight requests.

## Build & Run

```bash
just build   # go build -o bin/garmin-connect-mcp .
just run     # run the server on stdio
just test    # go test ./... (no network calls)
just smoke   # pipe initialize + tools/list through the built binary
```

## Environment Variables

| Variable | Required | Description |
|----------|----------|-------------|
| `GARMIN_API_KEY` | Yes | Personal API key (from `.env` or environment) |

For MCP clients, set the key in the client's `env` block — the client's
working directory is usually not the repo, so `.env` won't be found.

## Security

- `.env` is gitignored; keep permissions at 600 and never commit it
- Never log API keys (only the first 8 chars are echoed, to stderr)
- JWT lives in process memory only — no file persistence
- stdout carries JSON-RPC only; diagnostics go to stderr

## Error Handling

Errors wrap with `%w` and propagate out of the tool handler — the SDK reports
them as tool execution errors (`isError: true`). The server never exits on
tool failures; `main()` exits 1 only if the transport itself fails.

## Testing

- `activity_test.go` renders `samples/list-activities.json` and asserts
  exact table rows, plus pace/duration edge cases — no network calls.
- `server_test.go` connects an MCP client over `mcp.NewInMemoryTransports()`
  and asserts the `list_activities` tool advertises optional `limit`,
  `startDate`, `endDate` arguments; also unit-tests `normalizedLimit()` and
  `validate()`.
- `garmin_test.go` unit-tests `activityQueryParams()` (notably: no `limit`
  param when the limit is omitted) — no network calls.
- Never add tests that call Garmin — mock the HTTP client instead.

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
