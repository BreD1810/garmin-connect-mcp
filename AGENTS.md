# Garmin Connect MCP Server - Agent Documentation

## Executive Summary

This Go application provides client-side authentication with Garmin Connect's personal API. The architecture follows clean separation: authentication logic in `auth/auth.go`, application entry in `cmd/`, and a standalone curl emulator in `garmin_token.go`. All recipes automatically read from `.env` via `justfile`.

**Key characteristics:**
- Pure Go standard library (no external dependencies)
- Reads API key from env var → `.env` file fallback
- JWT token generation at `/personal-api/personal-api-key/token` endpoint
- Automatic `.env` loading in all Just recipes

---

## Project Structure

```
garmin-connect-mcp/
├── garmin_token.go          # Curl emulator script (root-level)
├── main.go                  # Root entry point (deprecated, use cmd/)
├── auth/
│   └── auth.go              # Core authentication logic
├── cmd/garmin-connect-mcp/
│   └── main.go              # Compiled application entry
├── justfile                 # Just recipes with auto .env loading
├── .env.example             # Environment variable template
├── .env                     # Local config (gitignored)
├── go.mod                   # Go module definition
└── go.sum                   # Dependency checksums
```

---

## Package Structure & Responsibilities

### `auth/auth.go` - Authentication Logic

**Core Functions:**

#### `LoadAPIKey() (string, error)`

Loads API key with priority: env var → `.env` file.

**Behavior:**
- Checks `GARMIN_API_KEY` environment variable first
- Falls back to `.env` file if env is empty
- Returns error if neither source available
- Parses KEY=VALUE format, strips quotes, handles comments

#### `FetchPersonalAPIToken(apiKey string) ([]byte, error)`

Makes authenticated POST request to Garmin token endpoint.

**Request Details:**
- **Endpoint:** `/personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token`
- **Method:** POST
- **Headers:** `Authorization: ApiKey <key>`, `Content-Type: application/json`
- **Timeout:** Uses Go defaults (GET/HEAD: 100s, others: 300s)

**Error Handling:**
- Non-2xx status codes → error with descriptive message
- HTTP errors wrapped via `%w` for caller inspection

#### `parseEnvLine(line string) (string, string, bool)`

Private helper for parsing single env line. Returns `(key, value, isValid)`.

### `cmd/garmin-connect-mcp/main.go` - Application Entry Point

**Flow:**
1. Load API key via `auth.LoadAPIKey()`
2. Fetch token via `auth.FetchPersonalAPIToken(apiKey)`
3. Unmarshal JSON response
4. Print formatted output to stdout
5. Exit code 1 on error

### `garmin_token.go` - Curl Emulator

Standalone script that emulates:
```bash
curl -X POST 'https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token' \
  -H "Authorization: ApiKey <key>"
```

**Features:**
- Auto-reads `.env` if present
- Falls back to `GARMIN_API_KEY` env var
- Validates key exists before request
- Displays response status and body

### `justfile` - Build Automation

**Recipes available via `just --list`:**

```bash
get-token:         # Fetch token (auto-loads .env)
    export GARMIN_API_KEY=${GARMIN_API_KEY:-example}
    go run garmin_token.go
```

---

## API Documentation

### Token Generation Endpoint

```http
POST https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token
Authorization: ApiKey <your-api-key>
Content-Type: application/json
Accept: application/json
```

**Response (JWT token):**

```json
{
  "personal-apitoken": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "token-type": "Bearer"
}
```

**Fields:**
- `personal-apitoken`: JWT for API access
- `token-type`: Always "Bearer"

---

## Build & Run

### Using Just (Recommended)

```bash
just --list         # See all commands
just get-token      # Fetch token (auto-loads .env)
```

### Direct Go Execution

```bash
go run garmin_token.go              # Curl emulator
go run ./cmd/garmin-connect-mcp/main.go  # Full app
```

### Build Binary

```bash
go build -o bin/garmin-connect-mcp ./cmd/garmin-connect-mcp
./bin/garmin-connect-mcp
```

---

## Environment Variables

| Variable | Required* | Description |
|----------|-----------|-------------|
| `GARMIN_API_KEY` | Yes* | Personal API key (*OAuth2 alternative exists) |
| `GARMIN_OAUTH_CLIENT_ID` | Optional | OAuth2 client ID |
| `GARMIN_OAUTH_CLIENT_SECRET` | Optional | OAuth2 client secret |
| `GARMIN_OAUTH_REFRESH_TOKEN` | Optional | OAuth2 refresh token |

---

## Dependencies

**Pure Go standard library only:**
- `net/http` - HTTP requests
- `os`, `bufio`, `strings` - File/string operations
- `fmt`, `encoding/json` - Formatting/JSON parsing
- `io` - Buffered reading

---

## Security Considerations

1. **`.env` file:** Never commit to version control (excluded by `.gitignore`)
2. **File permissions:** `.env` mounted with 600 permissions
3. **Never log API keys** in production code
4. **Validate keys** before use in production environments

---

## Error Handling Pattern

All errors wrapped with `%w`:

```go
if err != nil {
    return nil, fmt.Errorf("build request: %w", err)
}
```

Main catches and prints to stderr before exit code 1.

---

## Testing Guidelines

Mock HTTP client to avoid actual API calls:

```go
func TestFetchToken(t *testing.T) {
    mockedClient := &http.Client{}
    resp, err := FetchPersonalAPIToken("valid-key")
    if err != nil {
        t.Errorf("unexpected error: %v", err)
    }
}
```

---

## Troubleshooting

| Issue | Solution |
|-------|----------|
| Build errors | Run `go mod download` from module root |
| Permission denied | `rm -f .env && cp .env.example .env` |
| Auth errors | Verify API key format/permissions via manual curl |

**Manual debug command:**
```bash
curl -X POST 'https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token' \
  -H "Authorization: ApiKey your-api-key" -v
```

---

## Documentation Maintenance Guidelines

### Update This File When:

- **Adding/changing files:** Update directory structure section
- **Modifying functions:** Document signatures and behavior
- **Changing build procedures:** Update build/run instructions  
- **Adding config options:** Document new environment variables
- **Modifying endpoints:** Update API documentation

### Self-Update Checklist Before Committing:

- [ ] Directory structure accurate?
- [ ] All function signatures documented?
- [ ] Complex implementation details explained?
- [ ] Error patterns documented correctly?

### Principles:

**Document, don't assume.** If someone would ask "how was this implemented?", document it.

**Good:**
- ✅ Document before/during implementation
- ✅ Include examples for complex logic
- ✅ Update all relevant sections

**Avoid:**
- ❌ Adding code without documentation
- ❌ Relying on external docs that may not exist
- ❌ "It's simple, I'll explain later" (document anyway)
