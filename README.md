# Garmin Connect MCP Server

A Go command-line tool that authenticates with Garmin Connect's personal API
and prints a markdown table of your recent activities.

## Features

- Fetches a personal API token and caches it in memory for 24 hours
- Reads the API key from `GARMIN_API_KEY`, falling back to a `.env` file
- Prints a GitHub-flavored markdown table of activities to stdout
- All diagnostics go to stderr, so stdout pipes cleanly to a file
- Zero dependencies — Go standard library only

## Output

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

just                    # run (auto-loads .env)
# or without just:
export GARMIN_API_KEY="your-key"
go run garmin_token.go
```

Save the table to a file:

```bash
go run garmin_token.go > activities.md   # diagnostics still show in the terminal
```

### Just recipes

```bash
just --list    # see available commands
just get-token # run the program (fetches token + prints activity table)
```

> The `get-token` recipe name is historical — it now runs the full flow:
> fetch a token, retrieve your activities, print the table.

## Build

```bash
go build -o bin/garmin-connect-mcp .
./bin/garmin-connect-mcp
```

## Tests

```bash
go test ./...
```

Tests render `samples/list-activities.json` (a captured API response) and make
no network calls. `samples/` is gitignored, so on a fresh clone the tests
require you to place a captured activity-list response at that path.

## Project Structure

```
garmin-connect-mcp/
├── garmin_token.go       # Token fetch/caching + activity table output
├── garmin_token_test.go  # Unit tests (table rendering/formatting)
├── justfile              # just recipes with automatic .env loading
├── .env.example          # Template for .env (gitignored)
├── samples/              # Captured API responses used by tests (gitignored)
├── go.mod / go.sum
├── README.md             # This file
└── AGENTS.md             # Agent/developer documentation
```

## Authentication

The tool uses Garmin's **direct personal API key** flow only:

1. Reads `GARMIN_API_KEY` from a `.env` file, or from the environment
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

## Troubleshooting

| Issue | Solution |
|-------|----------|
| `GARMIN_API_KEY is not set` | Create `.env` from `.env.example`, or export the variable |
| Auth errors | Verify the key with the manual `curl` above |
| Build errors | `go mod download` |
