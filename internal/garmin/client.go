// Package garmin implements the Garmin Connect HTTP client, activity
// formatting, and FIT record decoding used by the MCP server.
package garmin

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	activityEndpoint = "https://personal.connectapi.garmin.com/activitylist-service/activities/search/activities"
	tokenEndpoint    = "https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token"
	downloadEndpoint = "https://personal.connectapi.garmin.com/download-service/files/activity/%d"
	tokenCacheTTL    = 24 * time.Hour // JWT token lifetime (24 hours)

	requestTimeout = 30 * time.Second

	// maxErrorBodyBytes bounds how much of a failed response body is read for
	// diagnostics, so errors never dump an entire Garmin response.
	maxErrorBodyBytes = 512

	// browserUserAgent is required by the activity download endpoint, which
	// rejects the default Go HTTP client user agent.
	browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

// logger records package diagnostics. It discards output by default so
// library callers stay quiet; SetLogger installs the process-wide logger.
var logger = slog.New(slog.DiscardHandler)

// SetLogger sets the logger used for Garmin diagnostics. A nil logger is
// ignored, leaving the current logger in place.
func SetLogger(l *slog.Logger) {
	if l != nil {
		logger = l
	}
}

// Client is a Garmin Connect personal API client. It owns one HTTP transport
// and one JWT cache, and is safe for concurrent use. Tests can point its
// endpoint fields at an httptest.Server.
type Client struct {
	httpClient *http.Client

	tokenURL    string
	activityURL string
	downloadURL string
	apiKey      string

	tokenMu   sync.Mutex
	jwt       string
	jwtExpiry time.Time
}

// NewClient returns a Client configured for Garmin's public personal API. The
// API key is read from a .env file or GARMIN_API_KEY the first time a token is
// needed.
func NewClient() *Client {
	return &Client{
		httpClient:  &http.Client{Timeout: requestTimeout},
		tokenURL:    tokenEndpoint,
		activityURL: activityEndpoint,
		downloadURL: downloadEndpoint,
	}
}

// defaultClient backs the package-level Fetch* functions.
var defaultClient = NewClient()

// readErrorBody reads at most maxErrorBodyBytes from r for a diagnostic
// message. Failed response bodies are untrusted and can be arbitrarily large,
// so callers log only this bounded, trimmed snippet and keep the body out of
// returned errors.
func readErrorBody(r io.Reader) string {
	body, _ := io.ReadAll(io.LimitReader(r, maxErrorBodyBytes))
	return snippet(body)
}

// snippet trims a response body to maxErrorBodyBytes for logging.
func snippet(body []byte) string {
	if len(body) > maxErrorBodyBytes {
		body = body[:maxErrorBodyBytes]
	}
	return strings.TrimSpace(string(body))
}

// request sends an HTTP request with the supplied headers using the client's
// shared transport. Every Garmin call goes through here so the timeout and
// connection pool apply uniformly.
func (c *Client) request(ctx context.Context, method, endpoint string, headers http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
	if err != nil {
		return nil, err
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	return c.httpClient.Do(req)
}

// get performs an authenticated GET, adding query parameters and merging
// caller-supplied headers with the bearer token.
func (c *Client) get(ctx context.Context, endpoint string, query map[string]string, headers http.Header) (*http.Response, error) {
	token, err := c.token(ctx)
	if err != nil {
		return nil, err
	}

	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	if len(query) > 0 {
		q := u.Query()
		for key, value := range query {
			q.Set(key, value)
		}
		u.RawQuery = q.Encode()
	}

	h := make(http.Header, len(headers)+2)
	for key, values := range headers {
		h[key] = append([]string(nil), values...)
	}
	h.Set("Authorization", "Bearer "+token)
	if h.Get("Accept") == "" {
		h.Set("Accept", "application/json")
	}

	return c.request(ctx, http.MethodGet, u.String(), h)
}

// token returns a valid JWT, fetching and caching a fresh one when the cached
// token has expired. The API key comes from a .env file, falling back to the
// GARMIN_API_KEY environment variable.
func (c *Client) token(ctx context.Context) (string, error) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()

	// Reuse the cached token while it is unexpired; no network call.
	if c.jwt != "" && !c.jwtExpiry.Before(time.Now()) {
		logger.Debug("using cached JWT token", "expires", c.jwtExpiry)
		return c.jwt, nil
	}

	apiKey := c.apiKey
	if apiKey == "" {
		apiKey = resolveAPIKey()
	}
	if apiKey == "" {
		return "", fmt.Errorf("GARMIN_API_KEY is not set; export it or add it to a .env file in the working directory")
	}

	// Echo only a short preview of the key, never the whole secret.
	preview := apiKey
	if len(preview) > 8 {
		preview = preview[:8]
	}
	logger.Debug("fetching fresh token", "endpoint", c.tokenURL, "key_preview", preview+"...")

	resp, err := c.request(ctx, http.MethodPost, c.tokenURL, http.Header{
		"Authorization": {"ApiKey " + apiKey},
		"Content-Type":  {"application/json"},
	})
	if err != nil {
		return "", fmt.Errorf("request token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		logger.Debug("token request failed", "status", resp.Status, "body", snippet(body))
		return "", fmt.Errorf("token endpoint returned %s", resp.Status)
	}

	// Garmin returns a raw JWT string as the response body.
	token := strings.TrimSpace(string(body))
	if token == "" {
		return "", fmt.Errorf("token endpoint returned an empty token")
	}

	c.jwt = token
	c.jwtExpiry = time.Now().Add(tokenCacheTTL)
	logger.Debug("fetched fresh token", "ttl", tokenCacheTTL)
	return token, nil
}

// resolveAPIKey reads GARMIN_API_KEY from a .env file in the working directory,
// falling back to the environment.
func resolveAPIKey() string {
	if key := getApiKeyFromFile(); key != "" {
		return key
	}
	return os.Getenv("GARMIN_API_KEY")
}

// getApiKeyFromFile reads the API key from a .env file in the working
// directory, or returns "" if it is absent.
func getApiKeyFromFile() string {
	content, err := os.ReadFile(".env")
	if err != nil {
		return ""
	}

	// Look for GARMIN_API_KEY= in the file and take the rest of the line.
	idx := strings.Index(string(content), `GARMIN_API_KEY=`)
	if idx == -1 {
		return ""
	}

	value := string(content[idx+len(`GARMIN_API_KEY=`):])
	if end := strings.Index(value, "\n"); end != -1 {
		value = value[:end]
	}
	return strings.TrimSpace(value)
}
