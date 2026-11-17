# Garmin Connect MCP Server - Agent Documentation

## Executive Summary

This Go application provides client-side authentication with Garmin Connect's personal API. The architecture includes: JWT token caching for efficient reuse within 24-hour windows, standalone curl emulator script, and automatic `.env` file loading.

**Key characteristics:**
- Pure Go standard library (no external dependencies)
- Reads API key from env var → `.env` file fallback
- **JWT token generation with automatic caching** (24-hour TTL)
- In-memory token cache for process persistence
- Automatic `.env` loading in all Just recipes

---

## Project Structure

```
garmin-connect-mcp/
├── garmin_token.go          # Curl emulator with built-in JWT token caching
├── main.go                  # Deprecated root entry point
├── go.mod                   # Go module definition
├── go.sum                   # Dependency checksums
├── justfile                 # Just recipes with auto .env loading
├── .env.example             # Environment variable template
├── .env                     # Local config (gitignored)
├── AGENTS.md                # Agent documentation (this file)
└── README.md
```

---

## API Documentation

### Token Generation Endpoint

**Endpoint:**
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

### Token Caching

The application implements in-memory token caching to reuse JWT tokens within their 24-hour lifetime.

**Cache Implementation:**
- **Type:** In-memory `CachedToken` struct with TTL (Time-To-Live)
- **TTL Duration:** 24 hours (matching Garmin's JWT token lifetime)
- **Storage:** Process-level memory variable
- **Auto-refresh:** Caches automatically when fresh token is fetched

**Cache Behavior:**
1. On startup or after cache expiry, fetches new JWT token from Garmin
2. Parses JSON response to extract `personal-apitoken`
3. Stores JWT with expiration timestamp (now + 24h)
4. Subsequent requests reuse cached JWT until expiry
5. When expired, refetches fresh token and updates cache

**First Run vs Cached:**
- **First run (or after 24h):** Fetches JWT from Garmin API and caches it
- **Same process, subsequent runs:** Uses cached JWT automatically (no API calls needed)
- **Different process instances:** Each invocation is a new process - token expires at startup to fetch fresh one
- **After 24h:** Cache expires, fetches new token, continues caching

**Performance Benefit:**
- Eliminates API calls for same-day usage after initial cache population
- Reduces latency by avoiding network requests on each invocation

---

### `garmin_token.go` - Curl Emulator with Token Caching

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
- **Implements JWT token caching with 24-hour TTL**
- **First run fetches and caches token from Garmin API**
- **Subsequent runs reuse cached JWT automatically**

**Types and Structs:**
```go
type CachedToken struct {
    JWTToken   string `json:"personal-apitoken"`
    Expires    time.Time
}
```

**Core Functions:**

#### `getTokenWithCache() ([]byte, error)`
Fetches or retrieves cached JWT token from Garmin API.

**Behavior:**
- Checks if valid cached token exists (`cachedToken.JWTToken != ""`)
- Checks if cache is expired (`!cachedToken.Expires.Before(now)`)
- If valid: uses cached JWT for API request
- If expired/empty: fetches fresh token and caches it
- Returns response body on success

**Cache Initialization:**
```go
var cachedToken *CachedToken = &CachedToken{
    JWTToken:   "",
    Expires:    time.Now().Add(-tokenCacheTTL), // Expired initially
}
```

#### `makeRequest(apiKey string) (*http.Response, error)`
Makes authenticated POST request to Garmin token endpoint.

**Headers:**
- `Authorization: ApiKey <key>` (uses cached JWT or personal API key)
- `Content-Type: application/json`

**Response Parsing:**
Extracts `personal-apitoken` from JSON response and caches it.

---

### Environment Variables

| Variable | Required* | Description |
|----------|-----------|-------------|
| `GARMIN_API_KEY` | Yes* | Personal API key for initial token fetch (*OAuth2 alternative exists) |
| `TOKEN_CACHE_TTL` | Optional | Token cache duration in hours (default: 24) |

---

## Build & Run

### Using Direct Go Execution

```bash
go run garmin_token.go              # Fetches/caches token and displays it
go run ./cmd/garmin-connect-mcp/main.go  # Full app
```

### Build Binary

```bash
go build -o bin/garmin-connect-mcp ./cmd/garmin-connect-mcp
./bin/garmin-connect-mcp
```

---

## Security Considerations

1. **`.env` file:** Never commit to version control (excluded by `.gitignore`)
2. **File permissions:** `.env` mounted with 600 permissions
3. **Never log API keys** in production code
4. **Validate keys** before use in production environments
5. **JWT Token Caching:** Stored only in memory; cleared on process restart
6. **Secure JWT storage:** Token cached in memory only - no file-based persistence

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

## Dependencies

**Pure Go standard library only:**
- `net/http` - HTTP requests
- `os`, `bufio`, `strings` - File/string operations
- `fmt`, `encoding/json` - Formatting/JSON parsing
- `io` - Buffered reading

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
