package garmin

import (
	"fmt"
	"math"
	"strings"
	"time"
)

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

// RenderActivitiesTable builds a GitHub-flavored markdown table with one row
// per activity. Columns: activity ID, date, name, type, distance, duration,
// avg pace, avg HR, elevation, aerobic/anaerobic training effect.
func RenderActivitiesTable(activities []Activity) string {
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

// RenderStreamsMarkdown generates a markdown summary with optional column
// filtering. A zero-value selector enables all columns, so omitting the
// columns argument keeps the full-table default.
func RenderStreamsMarkdown(s *StreamSummary, columns ColumnSelector) string {
	if columns == (ColumnSelector{}) {
		columns = allColumns()
	}

	if len(s.Points) == 0 {
		return fmt.Sprintf("## Activity %d — Stream Summary\n\nNo data points found.", s.ActivityID)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Activity %d — Stream Summary\n\n", s.ActivityID))
	sb.WriteString(fmt.Sprintf("- **Samples:** %d (one every %ds)\n", s.PointCount, s.SampleSecs))
	sb.WriteString(fmt.Sprintf("- **Period:** %s → %s\n", s.Start.Format(time.RFC3339), s.End.Format(time.RFC3339)))
	sb.WriteString(fmt.Sprintf("- **Avg HR:** %.0f bpm | **Max HR:** %d bpm\n", s.AvgHR, s.MaxHR))
	cadenceStr := ""
	if s.AvgCadenceRPM > 0 {
		cadenceStr = fmt.Sprintf(" | **Avg Cadence:** %.1f rpm | **Max Cadence:** %d rpm", s.AvgCadenceRPM, s.MaxCadenceRPM)
	}
	powerStr := ""
	if s.AvgRunningPower > 0 {
		powerStr = fmt.Sprintf("\n- **Avg Running Power:** %d W | **Max Running Power:** %d W", s.AvgRunningPower, s.MaxRunningPower)
	}
	sb.WriteString(fmt.Sprintf("- **Avg Speed:** %.2f m/s | **Distance:** %.1f km | **Elevation:** %.0f m%s\n", s.AvgSpeedMPS, s.Distance/1000.0, s.Elevation, cadenceStr))
	if powerStr != "" {
		sb.WriteString(powerStr)
	}
	gctStr := ""
	if s.AvgGroundContactTime > 0 {
		gctStr = fmt.Sprintf("\n- **Avg Ground Contact Time:** %.1f ms | **Max Ground Contact Time:** %d ms", s.AvgGroundContactTime, s.MaxGroundContactTime)
	}
	sb.WriteString(gctStr)

	// Build dynamic header based on selected columns
	colNames := make([]string, 0)
	if columns.Timestamp {
		colNames = append(colNames, "Time (UTC)")
	}
	if columns.HeartRate {
		colNames = append(colNames, "HR (bpm)")
	}
	if columns.Cadence {
		colNames = append(colNames, "Cadence (rpm)")
	}
	if columns.Speed {
		colNames = append(colNames, "Speed (m/s)")
	}
	if columns.Distance {
		colNames = append(colNames, "Distance (m)")
	}
	if columns.Elevation {
		colNames = append(colNames, "Altitude (m)")
	}
	if columns.VerticalOscillation {
		colNames = append(colNames, "Vertical Oscillation (mm)")
	}
	if columns.RunningPower {
		colNames = append(colNames, "Running Power (W)")
	}
	if columns.GroundContactTime {
		colNames = append(colNames, "GCT (ms)")
	}

	sb.WriteString(fmt.Sprintf("\n### Downsampled Records\n\n| %s |\n", strings.Join(colNames, " | ")))
	separators := make([]string, len(colNames))
	for i := range separators {
		separators[i] = "---"
	}
	sb.WriteString(fmt.Sprintf("| %s |\n", strings.Join(separators, " | ")))
	// Build each row with proper markdown table formatting: | col1 | col2 | ...
	for _, p := range s.Points {
		line := "|"
		if columns.Timestamp {
			line = line + " " + p.Timestamp
		}
		if columns.HeartRate {
			if line == "" {
				line = fmt.Sprintf("| %d", p.HeartRate)
			} else {
				line = fmt.Sprintf("%s | %d", line, p.HeartRate)
			}
		}
		if columns.Cadence {
			cadenceCol := "n/a"
			if p.Cadence > 0 {
				cadenceCol = fmt.Sprintf("%d", p.Cadence)
			}
			if line == "" {
				line = cadenceCol
			} else {
				line = fmt.Sprintf("%s | %s", line, cadenceCol)
			}
		}
		if columns.Speed {
			if line == "" {
				line = fmt.Sprintf("| %.3f", p.Speed)
			} else {
				line = fmt.Sprintf("%s | %.3f", line, p.Speed)
			}
		}
		if columns.Distance {
			if line == "" {
				line = fmt.Sprintf("| %.0f", p.Distance)
			} else {
				line = fmt.Sprintf("%s | %.0f", line, p.Distance)
			}
		}
		if columns.Elevation {
			if line == "" {
				line = fmt.Sprintf("| %.0f", p.Elevation)
			} else {
				line = fmt.Sprintf("%s | %.0f", line, p.Elevation)
			}
		}
		if columns.VerticalOscillation {
			if line == "" {
				line = fmt.Sprintf("| %.0f", p.VerticalOscillation)
			} else {
				line = fmt.Sprintf("%s | %.0f", line, p.VerticalOscillation)
			}
		}
		if columns.RunningPower {
			powerCol := "n/a"
			if p.RunningPower > 0 {
				powerCol = fmt.Sprintf("%d", p.RunningPower)
			}
			if line == "" {
				line = powerCol
			} else {
				line = fmt.Sprintf("%s | %s", line, powerCol)
			}
		}
		if columns.GroundContactTime {
			gctCol := "n/a"
			if p.GroundContactTime > 0 {
				gctCol = fmt.Sprintf("%.0f", p.GroundContactTime)
			}
			if line == "" {
				line = gctCol
			} else {
				line = fmt.Sprintf("%s | %s", line, gctCol)
			}
		}
		sb.WriteString(line + "\n")
	}

	sb.WriteString("\nThe full downsampled series is also returned as structured JSON in the tool result.")
	return sb.String()
}
