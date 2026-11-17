package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	tokenEndpoint    = "https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token"
	activityEndpoint = "https://personal.connectapi.garmin.com/activitylist-service/activities/search/activities"
	tokenCacheTTL    = 24 * time.Hour // JWT token lifetime (24 hours)
)

// CachedToken holds the JWT token and its expiration time
type CachedToken struct {
	JWTToken string `json:"personal-apitoken"`
	Expires  time.Time
}

var cachedToken *CachedToken = &CachedToken{JWTToken: "", Expires: time.Now().Add(-tokenCacheTTL)}

func getTokenWithCache() ([]byte, error) {
	now := time.Now()

	// Check if we have a valid cached token
	if cachedToken.JWTToken != "" && !cachedToken.Expires.Before(now) {
		fmt.Printf("\nUsing cached JWT token (expires: %s)\n", cachedToken.Expires.Format(time.RFC3339))

		// Make request with cached JWT token
		resp, err := makeRequest(tokenEndpoint, cachedToken.JWTToken)
		if err != nil {
			fmt.Printf("Error making request: %v\n", err)
			return nil, err
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		fmt.Printf("\nResponse Status: %s\n", resp.Status)
		fmt.Printf("Response Body: %s\n", string(body))
		return body, nil
	}

	// No valid cache - fetch fresh token and get JWT
	fmt.Printf("No valid cached token. Fetching fresh token...\n")

	// Try to load .env file first
	apiKey := getApiKeyFromFile()

	// Fall back to environment variable if not found in file
	if apiKey == "" {
		apiKey = os.Getenv("GARMIN_API_KEY")
	}

	// Validate API key was found
	if apiKey == "" {
		fmt.Println("Error: GARMIN_API_KEY is not set")
		fmt.Println("  - Set the environment variable: export GARMIN_API_KEY=your_key_here")
		fmt.Println("  - Or create a .env file with: GARMIN_API_KEY=your_key_here")
		os.Exit(1)
	}

	fmt.Printf("Garmin Connect API Token Request\n")
	fmt.Printf("================================\n\n")
	fmt.Printf("Endpoint: %s\n", tokenEndpoint)
	fmt.Printf("Authorization Header: ApiKey %s...\n\n", apiKey[:8])

	// Make the request to fetch fresh token
	resp, err := makeRequest(tokenEndpoint, apiKey)
	if err != nil {
		fmt.Printf("Error making request: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	// Parse response - Garmin API returns a raw JWT string directly (not wrapped in JSON)
	token := strings.TrimSpace(string(body))

	// Cache the JWT token with 24-hour expiration
	cachedToken = &CachedToken{
		JWTToken: token,
		Expires:  time.Now().Add(tokenCacheTTL),
	}

	fmt.Printf("\nFetched fresh token and cached for %s\n", tokenCacheTTL)
	return body, nil
}

// getApiKeyFromFile reads the API key from a .env file if it exists
func getApiKeyFromFile() string {
	f, err := os.Open(".env")
	if err != nil {
		return ""
	}
	defer f.Close()

	content, _ := io.ReadAll(f)

	// Look for GARMIN_API_KEY= in the file and extract everything after = until newline
	idx := strings.Index(string(content), `GARMIN_API_KEY=`)
	if idx == -1 {
		return ""
	}

	start := idx + len(`GARMIN_API_KEY=`)
	end := strings.Index(string(content[start:]), "\n")
	if end == -1 {
		return string(content[start:])
	}

	return string(content[start : start+end])
}

// makeAuthenticatedRequest makes an authenticated GET request to Garmin API with optional query parameters
func makeAuthenticatedRequest(endpoint string, jwtToken string, queryParams map[string]string) (*http.Response, error) {
	client := &http.Client{}

	// Start with the endpoint URL
	url := endpoint

	// Add query params if provided
	if len(queryParams) > 0 {
		queryParts := []string{}
		for k, v := range queryParams {
			queryParts = append(queryParts, fmt.Sprintf("%s=%s", k, v))
		}
		url += "?" + strings.Join(queryParts, "&")
	}

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", jwtToken))
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	return resp, nil
}

// makeRequest makes an authenticated request to Garmin endpoints (for POST/token calls)
func makeRequest(endpoint string, apiKey string) (*http.Response, error) {
	client := &http.Client{}

	req, err := http.NewRequest("POST", endpoint, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", fmt.Sprintf("ApiKey %s", apiKey))
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	return resp, nil
}

func main() {
	_, err := getTokenWithCache()
	if err != nil {
		fmt.Printf("Error: %v\n", err)
		os.Exit(1)
	}

	// Fetch activities using JWT token with limit=3
	fmt.Println("")
	fmt.Println("")
	fmt.Println("==============================================")
	fmt.Printf("Token: %s\n", cachedToken.JWTToken[:50]+"...")
	fmt.Printf("Expires: %s\n", cachedToken.Expires.Format(time.RFC3339))

	// Call activities endpoint using JWT token with limit=3
	fmt.Println("")
	fmt.Println("Fetching activities...")
	resp, err := makeAuthenticatedRequest(activityEndpoint, cachedToken.JWTToken, map[string]string{"limit": "3"})
	if err != nil {
		fmt.Printf("Error fetching activities: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	fmt.Printf("Response Status: %s\n", resp.Status)
	fmt.Printf("Activities:\n%s\n", string(body))
}
