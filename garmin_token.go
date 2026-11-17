package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	tokenEndpoint    = "https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token"
	activityEndpoint = "https://personal.connectapi.garmin.com/activitylist-service/activities/search/activities"
	tokenCacheTTL    = 24 * time.Hour // JWT token lifetime (24 hours)
)

// httpClient is shared by all Garmin requests so connections are pooled and
// every call is bounded by a timeout.
var httpClient = &http.Client{Timeout: 30 * time.Second}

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

// fetchActivities returns the count most recent activities from Garmin,
// authenticating with a cached or freshly fetched JWT.
func fetchActivities(ctx context.Context, count int) ([]Activity, error) {
	token, err := getTokenWithCache(ctx)
	if err != nil {
		return nil, err
	}

	resp, err := makeAuthenticatedRequest(ctx, activityEndpoint, token, map[string]string{"limit": strconv.Itoa(count)})
	if err != nil {
		return nil, fmt.Errorf("fetch activities: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read activities response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("activity list request failed: %s", resp.Status)
	}

	var activities []Activity
	if err := json.Unmarshal(body, &activities); err != nil {
		return nil, fmt.Errorf("parse activities: %w", err)
	}
	return activities, nil
}

// Activity mirrors the fields of an object returned by the Garmin activity
// list endpoint that are needed for the output table.
type Activity struct {
	ActivityName   string `json:"activityName"`
	StartTimeLocal string `json:"startTimeLocal"`
	ActivityType   struct {
		TypeKey string `json:"typeKey"`
	} `json:"activityType"`
	Distance                float64 `json:"distance"`
	Duration                float64 `json:"duration"`
	AverageSpeed            float64 `json:"averageSpeed"`
	AverageHR               float64 `json:"averageHR"`
	ElevationGain           float64 `json:"elevationGain"`
	AerobicTrainingEffect   float64 `json:"aerobicTrainingEffect"`
	AnaerobicTrainingEffect float64 `json:"anaerobicTrainingEffect"`
}

// formatDuration renders seconds as m:ss, or h:mm:ss when the duration is an
// hour or longer.
func formatDuration(seconds float64) string {
	total := int(math.Round(seconds))
	hours := total / 3600
	minutes := (total % 3600) / 60
	secs := total % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, secs)
	}
	return fmt.Sprintf("%d:%02d", minutes, secs)
}

// formatPace converts an average speed in m/s to a min:sec/km pace string.
// Returns "n/a" when there is no distance to pace against.
func formatPace(averageSpeed float64) string {
	if averageSpeed <= 0 {
		return "n/a"
	}
	secondsPerKm := int(math.Round(1000 / averageSpeed))
	return fmt.Sprintf("%d:%02d/km", secondsPerKm/60, secondsPerKm%60)
}

// formatDate trims a Garmin "2006-01-02 15:04:05" timestamp to minute
// precision, falling back to the raw string if it cannot be parsed.
func formatDate(startTimeLocal string) string {
	parsed, err := time.Parse("2006-01-02 15:04:05", startTimeLocal)
	if err != nil {
		return startTimeLocal
	}
	return parsed.Format("2006-01-02 15:04")
}

// formatOptional returns "n/a" for zero values, which Garmin uses as a
// placeholder for missing metrics (e.g. activities without heart rate data).
func formatOptional(value float64, format string) string {
	if value == 0 {
		return "n/a"
	}
	return fmt.Sprintf(format, value)
}

// renderActivitiesTable builds a GitHub-flavored markdown table with one row
// per activity. Columns: date, name, type, distance, duration, avg pace,
// avg HR, elevation, aerobic/anaerobic training effect.
func renderActivitiesTable(activities []Activity) string {
	var sb strings.Builder

	sb.WriteString("| Date | Activity | Type | Distance | Duration | Avg Pace | Avg HR | Elevation | Aerobic TE | Anaerobic TE |\n")
	sb.WriteString("|---|---|---|---|---|---|---|---|---|---|\n")

	for _, a := range activities {
		name := strings.ReplaceAll(a.ActivityName, "|", "\\|")
		sb.WriteString(fmt.Sprintf("| %s | %s | %s | %.2f km | %s | %s | %s | %.0f m | %s | %s |\n",
			formatDate(a.StartTimeLocal),
			name,
			a.ActivityType.TypeKey,
			a.Distance/1000,
			formatDuration(a.Duration),
			formatPace(a.AverageSpeed),
			formatOptional(a.AverageHR, "%.0f"),
			a.ElevationGain,
			fmt.Sprintf("%.1f", a.AerobicTrainingEffect),
			fmt.Sprintf("%.1f", a.AnaerobicTrainingEffect),
		))
	}

	return sb.String()
}
