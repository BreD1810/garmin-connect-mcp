package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const activityEndpoint = "https://personal.connectapi.garmin.com/activitylist-service/activities/search/activities"

// httpClient is shared by all Garmin requests so connections are pooled and
// every call is bounded by a timeout.
var httpClient = &http.Client{Timeout: 30 * time.Second}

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

// activityQueryParams builds the query string for the activity list endpoint.
// count <= 0 means "no limit" and omits the parameter entirely, so Garmin
// applies its own default (99). startDate and endDate are passed through
// as-is (YYYY-MM-DD); empty means unset.
func activityQueryParams(count int, startDate, endDate string) map[string]string {
	params := make(map[string]string)
	if count > 0 {
		params["limit"] = strconv.Itoa(count)
	}
	if startDate != "" {
		params["startDate"] = startDate
	}
	if endDate != "" {
		params["endDate"] = endDate
	}
	return params
}

// fetchActivities returns matching activities from Garmin, authenticating
// with a cached or freshly fetched JWT. count <= 0 omits the limit (Garmin
// then returns its default of 99); startDate and endDate (YYYY-MM-DD) bound
// the range, empty means unrestricted.
func fetchActivities(ctx context.Context, count int, startDate, endDate string) ([]Activity, error) {
	token, err := getTokenWithCache(ctx)
	if err != nil {
		return nil, err
	}

	resp, err := makeAuthenticatedRequest(ctx, activityEndpoint, token, activityQueryParams(count, startDate, endDate))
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
