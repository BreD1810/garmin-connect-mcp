package garmin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// MaxActivityLimit caps the number of activities a single request may return.
const MaxActivityLimit = 500

// Activity mirrors the fields of an object returned by the Garmin activity
// list endpoint that are needed for the output table.
type Activity struct {
	ActivityID     int    `json:"activityId"`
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

// FetchActivities returns matching activities from Garmin using the
// package-level client. count <= 0 omits the limit (Garmin then returns its
// default of 99); startDate and endDate (YYYY-MM-DD) bound the range, empty
// means unrestricted.
func FetchActivities(ctx context.Context, count int, startDate, endDate string) ([]Activity, error) {
	return defaultClient.FetchActivities(ctx, count, startDate, endDate)
}

// FetchActivities returns matching activities from Garmin, authenticating with
// a cached or freshly fetched JWT. count <= 0 omits the limit (Garmin then
// returns its default of 99); startDate and endDate (YYYY-MM-DD) bound the
// range, empty means unrestricted.
func (c *Client) FetchActivities(ctx context.Context, count int, startDate, endDate string) ([]Activity, error) {
	resp, err := c.get(ctx, c.activityURL, activityQueryParams(count, startDate, endDate), nil)
	if err != nil {
		return nil, fmt.Errorf("fetch activities: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		logger.Debug("activity list request failed", "status", resp.Status, "body", readErrorBody(resp.Body))
		return nil, fmt.Errorf("activity list request failed: %s", resp.Status)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read activities response: %w", err)
	}

	var activities []Activity
	if err := json.Unmarshal(body, &activities); err != nil {
		return nil, fmt.Errorf("parse activities: %w", err)
	}
	return activities, nil
}
