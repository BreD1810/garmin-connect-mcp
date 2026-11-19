package main

import (
	"fmt"
	"math"
	"strings"
	"time"
)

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

	sb.WriteString("| Activity ID | Date | Activity | Type | Distance | Duration | Avg Pace | Avg HR | Elevation | Aerobic TE | Anaerobic TE |\n")
	sb.WriteString("|---|---|---|---|---|---|---|---|---|---|---|\n")

	for _, a := range activities {
		name := strings.ReplaceAll(a.ActivityName, "|", "\\|")
		sb.WriteString(fmt.Sprintf("| %d | %s | %s | %s | %.2f km | %s | %s | %s | %.0f m | %s | %s |\n",
			a.ActivityID,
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
