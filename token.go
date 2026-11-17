package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	tokenEndpoint = "https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token"
	tokenCacheTTL = 24 * time.Hour // JWT token lifetime (24 hours)
)

// CachedToken holds the JWT token and its expiration time.
type CachedToken struct {
	JWTToken string `json:"personal-apitoken"`
	Expires  time.Time
}

var (
	tokenMu     sync.Mutex
	cachedToken = &CachedToken{JWTToken: "", Expires: time.Now().Add(-tokenCacheTTL)}
)

// getTokenWithCache returns a valid JWT, fetching and caching a fresh one when
// the cached token has expired. The API key comes from a .env file, falling
// back to the GARMIN_API_KEY environment variable. Safe for concurrent use.
func getTokenWithCache(ctx context.Context) (string, error) {
	tokenMu.Lock()
	defer tokenMu.Unlock()

	// Reuse the cached token while it is unexpired; no network call.
	if cachedToken.JWTToken != "" && !cachedToken.Expires.Before(time.Now()) {
		fmt.Fprintf(os.Stderr, "Using cached JWT token (expires: %s)\n", cachedToken.Expires.Format(time.RFC3339))
		return cachedToken.JWTToken, nil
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
	fmt.Fprintf(os.Stderr, "Fetching fresh token from %s (key: %s...)\n", tokenEndpoint, preview)

	resp, err := makeRequest(ctx, tokenEndpoint, apiKey)
	if err != nil {
		return "", fmt.Errorf("request token: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token endpoint returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	// Garmin returns a raw JWT string as the response body.
	token := strings.TrimSpace(string(body))
	if token == "" {
		return "", fmt.Errorf("token endpoint returned an empty token")
	}

	cachedToken = &CachedToken{JWTToken: token, Expires: time.Now().Add(tokenCacheTTL)}
	fmt.Fprintf(os.Stderr, "Fetched fresh token and cached for %s\n", tokenCacheTTL)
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
