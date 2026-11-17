# Garmin Connect MCP Server - Agent Documentation

## Overview

Pure Go (stdlib only) client for Garmin Connect's personal API. Fetches a JWT
token, then prints a markdown table of recent activities to stdout.

- API key from `GARMIN_API_KEY` env var, falling back to `.env`
- JWT cached in memory for 24h (Garmin token lifetime)
- `just` runs the program (`set dotenv-load` auto-loads `.env`)

## Project Structure

```
garmin-connect-mcp/
├── garmin_token.go       # Token fetch/caching + activity table output
├── garmin_token_test.go  # Unit tests (table rendering/formatting)
├── go.mod / go.sum
├── justfile              # `just` → go run garmin_token.go
├── .env.example          # Template; copy to .env (gitignored)
├── README.md
└── AGENTS.md
```

## API

### Token endpoint

```http
POST https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token
Authorization: ApiKey <your-api-key>
```

Response: `{"personal-apitoken": "<jwt>", "token-type": "Bearer"}`

### Token caching

`var cachedToken *CachedToken` holds `JWTToken` + `Expires` (now + 24h),
initialized expired. `getTokenWithCache()` reuses the JWT while unexpired,
otherwise reads the key (`.env` → env var), fetches a fresh token, and caches
it. The cache is process-memory only — every new process fetches once.

### Activity endpoint

`GET https://personal.connectapi.garmin.com/activitylist-service/activities/search/activities?limit=N`
with `Authorization: Bearer <jwt>`.

## Activity Table Output

`main()` prints a markdown table to stdout — its **only** stdout output. All
diagnostics go to stderr, so `./garmin-connect-mcp > activities.md` is clean.

Columns: Date | Activity | Type | Distance | Duration | Avg Pace | Avg HR | Elevation | Aerobic TE | Anaerobic TE

| Field | Source | Format |
|-------|--------|--------|
| Date | `startTimeLocal` | `2006-01-02 15:04`; raw string if unparseable |
| Distance | `distance` (m) | km, 2 decimals |
| Duration | `duration` (s) | `m:ss`; `h:mm:ss` when ≥ 1h (rounded) |
| Avg Pace | `averageSpeed` (m/s) | rounded `m:ss/km`; `n/a` if ≤ 0 |
| Avg HR | `averageHR` | whole number; `n/a` if 0 (no HR strap) |
| Elevation | `elevationGain` (m) | whole number + ` m` |
| Aerobic / Anaerobic TE | `aerobicTrainingEffect` / `anaerobicTrainingEffect` | 1 decimal — `0.0` is a real value ("no benefit"), never `n/a` |

Functions in `garmin_token.go`:

- `renderActivitiesTable([]Activity) string` — header, separator, one row per
  activity; escapes `|` in names.
- `formatDuration(seconds float64) string` — `m:ss` / `h:mm:ss`.
- `formatPace(averageSpeed float64) string` — m/s → `min:sec/km`.
- `formatDate(startTimeLocal string) string` — minute precision.
- `formatOptional(value float64, format string) string` — `n/a` for zero;
  used only for HR (training effect prints `%.1f` because `0.0` is meaningful).

## Build & Run

```bash
just                    # run
go test ./...           # tests (render the sample in samples/list-activities.json)
go build -o bin/garmin-connect-mcp .
```

## Environment Variables

| Variable | Required | Description |
|----------|----------|-------------|
| `GARMIN_API_KEY` | Yes | Personal API key (from `.env` or environment) |

## Security

- `.env` is gitignored; keep permissions at 600 and never commit it
- Never log API keys (only the first 8 chars are echoed, to stderr)
- JWT lives in process memory only — no file persistence

## Error Handling

Errors wrap with `%w`; `main()` prints to stderr and exits 1.

## Testing

`garmin_token_test.go` renders `samples/list-activities.json` and asserts
exact table rows, plus pace/duration edge cases — no network calls. Mock the
HTTP client for any new tests that hit Garmin.

## Troubleshooting

| Issue | Solution |
|-------|----------|
| Build errors | `go mod download` |
| Permission denied on `.env` | `cp .env.example .env && chmod 600 .env` |
| Auth errors | Verify key manually: `curl -X POST 'https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token' -H "Authorization: ApiKey your-key" -v` |

## Documentation Maintenance

Update this file when you add/rename files, change function signatures,
endpoints, build steps, or config options. Keep it terse: document behavior
and gotchas, not restatements of the code.
