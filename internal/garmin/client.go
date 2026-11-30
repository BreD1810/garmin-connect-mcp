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
	tokenCacheTTL    = 24 * time.Hour // JWT token lifetime (24 hours)

	// maxErrorBodyBytes bounds how much of a failed response body is read for
	// diagnostics, so errors never dump an entire Garmin response.
	maxErrorBodyBytes = 512
)

// httpClient is shared by all Garmin requests so connections are pooled and
// every call is bounded by a timeout.
var httpClient = &http.Client{Timeout: 30 * time.Second}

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

// makeRequest makes an authenticated POST request to a Garmin endpoint using
// the personal API key (used for the token exchange).
func makeRequest(ctx context.Context, endpoint string, apiKey string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf("ApiKey %s", apiKey))
	req.Header.Set("Content-Type", "application/json")
	return httpClient.Do(req)
}

// makeAuthenticatedRequest makes an authenticated GET request to a Garmin
// endpoint with optional query parameters.
func makeAuthenticatedRequest(ctx context.Context, endpoint string, jwtToken string, queryParams map[string]string) (*http.Response, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	if len(queryParams) > 0 {
		q := u.Query()
		for k, v := range queryParams {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", jwtToken))
	req.Header.Set("Accept", "application/json")
	return httpClient.Do(req)
}

// makeDownloadRequest makes an authenticated GET request for an activity file.
func makeDownloadRequest(ctx context.Context, endpoint, jwtToken string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", jwtToken))
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Accept", "application/json, application/xml, text/html, */*; q=0.8")
	req.Header.Set("Referer", "https://connect.garmin.com/")
	req.Header.Set("Origin", "https://connect.garmin.com")
	return httpClient.Do(req)
}

// cachedToken holds the JWT token and its expiration time.
type cachedToken struct {
	JWTToken string `json:"personal-apitoken"`
	Expires  time.Time
}

var (
	tokenMu    sync.Mutex
	tokenCache = &cachedToken{JWTToken: "", Expires: time.Now().Add(-tokenCacheTTL)}
)

// getTokenWithCache returns a valid JWT, fetching and caching a fresh one when
// the cached token has expired. The API key comes from a .env file, falling
// back to the GARMIN_API_KEY environment variable. Safe for concurrent use.
func getTokenWithCache(ctx context.Context) (string, error) {
	tokenMu.Lock()
	defer tokenMu.Unlock()

	// Reuse the cached token while it is unexpired; no network call.
	if tokenCache.JWTToken != "" && !tokenCache.Expires.Before(time.Now()) {
		logger.Debug("using cached JWT token", "expires", tokenCache.Expires)
		return tokenCache.JWTToken, nil
	}

	apiKey := getApiKeyFromFile()
	if apiKey == "" {
		apiKey = os.Getenv("GARMIN_API_KEY")
	}
	if apiKey == "" {
		return "", fmt.Errorf("GARMIN_API_KEY is not set; export it or add it to a .env file in the working directory")
	}

	// Echo only a short preview of the key, never the whole secret.
	preview := apiKey
	if len(preview) > 8 {
		preview = preview[:8]
	}
	logger.Debug("fetching fresh token", "endpoint", tokenEndpoint, "key_preview", preview+"...")

	resp, err := makeRequest(ctx, tokenEndpoint, apiKey)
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

	tokenCache = &cachedToken{JWTToken: token, Expires: time.Now().Add(tokenCacheTTL)}
	logger.Debug("fetched fresh token", "ttl", tokenCacheTTL)
	return token, nil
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
