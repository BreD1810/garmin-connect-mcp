package garmin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"
)

const (
	defaultSampleSecs = 60
	maxSampleSecs     = 3600
)

// ErrNoRecordStream reports that a FIT file contained no decodable record
// messages, for example a manually entered activity.
var ErrNoRecordStream = errors.New("no record stream found")

// ColumnSelector defines which columns to include in the output table.
// The zero value means "all columns": omit this field entirely to get the
// full table, preserving the default behaviour for callers that predate
// column filtering.
type ColumnSelector struct {
	Timestamp           bool `json:"timestamp,omitempty" jsonschema:"include ISO8601 UTC timestamp in table"`
	HeartRate           bool `json:"heart_rate,omitempty" jsonschema:"include heart rate (bpm)"`
	Cadence             bool `json:"cadence,omitempty" jsonschema:"include cadence (rpm, n/a when absent)"`
	Speed               bool `json:"speed,omitempty" jsonschema:"include speed (m/s)"`
	Distance            bool `json:"distance,omitempty" jsonschema:"include distance (m)"`
	Elevation           bool `json:"elevation,omitempty" jsonschema:"include altitude (m)"`
	VerticalOscillation bool `json:"vertical_oscillation,omitempty" jsonschema:"include vertical oscillation (mm)"`
	RunningPower        bool `json:"running_power,omitempty" jsonschema:"include running power (W, n/a when absent)"`
	GroundContactTime   bool `json:"ground_contact_time,omitempty" jsonschema:"include ground contact time (ms, n/a when absent)"`
}

// allColumns returns a selector with every column enabled.
func allColumns() ColumnSelector {
	return ColumnSelector{
		Timestamp:           true,
		HeartRate:           true,
		Cadence:             true,
		Speed:               true,
		Distance:            true,
		Elevation:           true,
		VerticalOscillation: true,
		RunningPower:        true,
		GroundContactTime:   true,
	}
}

// StreamPoint is one downsampled record.
type StreamPoint struct {
	Timestamp           string  `json:"timestamp"`
	HeartRate           int     `json:"heart_rate"`
	Cadence             int     `json:"cadence_rpm,omitempty"`
	Speed               float64 `json:"speed_mps"`
	Distance            float64 `json:"distance_m"`
	Elevation           float64 `json:"elevation_m"`
	VerticalOscillation float64 `json:"vertical_oscillation_mm"`
	RunningPower        int     `json:"running_power_watts,omitempty"`
	GroundContactTime   float64 `json:"ground_contact_time_ms,omitempty"`
}

// StreamSummary is the downsampled record stream plus aggregate statistics for
// one activity.
type StreamSummary struct {
	ActivityID           int           `json:"activity_id"`
	SampleSecs           int           `json:"sample_seconds"`
	PointCount           int           `json:"point_count"`
	Start                time.Time     `json:"start"`
	End                  time.Time     `json:"end"`
	AvgHR                float64       `json:"avg_hr_bpm"`
	MaxHR                int           `json:"max_hr_bpm"`
	AvgSpeedMPS          float64       `json:"avg_speed_mps"`
	Distance             float64       `json:"distance_m"`
	Elevation            float64       `json:"elevation_m"`
	AvgCadenceRPM        float64       `json:"avg_cadence_rpm,omitempty"`
	MaxCadenceRPM        int           `json:"max_cadence_rpm,omitempty"`
	AvgRunningPower      int           `json:"avg_running_power_watts,omitempty"`
	MaxRunningPower      int           `json:"max_running_power_watts,omitempty"`
	AvgGroundContactTime float64       `json:"avg_ground_contact_time_ms,omitempty"`
	MaxGroundContactTime int           `json:"max_ground_contact_time_ms,omitempty"`
	Points               []StreamPoint `json:"points"`
}

// FetchActivityStreams downloads an activity's FIT file, decodes its record
// stream, and downsamples it to one point every sampleSecs seconds (default
// 60, capped at 3600) using the package-level client. It returns
// ErrNoRecordStream when the file has no record messages.
func FetchActivityStreams(ctx context.Context, activityID, sampleSecs int) (*StreamSummary, error) {
	return defaultClient.FetchActivityStreams(ctx, activityID, sampleSecs)
}

// FetchActivityStreams downloads an activity's FIT file, decodes its record
// stream, and downsamples it to one point every sampleSecs seconds (default
// 60, capped at 3600). It returns ErrNoRecordStream when the file has no
// record messages.
func (c *Client) FetchActivityStreams(ctx context.Context, activityID, sampleSecs int) (*StreamSummary, error) {
	if sampleSecs <= 0 {
		sampleSecs = defaultSampleSecs
	}
	if sampleSecs > maxSampleSecs {
		sampleSecs = maxSampleSecs
	}

	fitBytes, err := c.downloadFIT(ctx, activityID)
	if err != nil {
		return nil, err
	}

	records, err := decodeRecords(fitBytes)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("%w for activity %d", ErrNoRecordStream, activityID)
	}

	logger.Debug("decoded record stream", "activity_id", activityID, "records", len(records))
	summary := downsampleRecords(records, sampleSecs, activityID)
	return &summary, nil
}

// downloadFIT fetches the activity file and returns the decompressed FIT
// payload, unwrapping gzip and ZIP containers when present.
//
// The request leaves Accept-Encoding unset so the HTTP transport negotiates
// and transparently decodes transport-level gzip. A gzip or ZIP payload that
// arrives without Content-Encoding is still unwrapped by decompressFIT.
func (c *Client) downloadFIT(ctx context.Context, activityID int) ([]byte, error) {
	endpoint := fmt.Sprintf(c.downloadURL, activityID)
	resp, err := c.get(ctx, endpoint, nil, downloadHeaders())
	if err != nil {
		return nil, fmt.Errorf("download activity %d: %w", activityID, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		logger.Debug("activity download failed",
			"activity_id", activityID,
			"status", resp.Status,
			"body", readErrorBody(resp.Body),
		)
		return nil, fmt.Errorf("download activity %d failed: %s", activityID, resp.Status)
	}

	fitBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}

	logger.Debug("downloaded activity file", "activity_id", activityID, "bytes", len(fitBytes))
	return decompressFIT(fitBytes)
}

// downloadHeaders are the browser-like headers the activity download endpoint
// requires. Accept-Encoding is intentionally left to the transport.
func downloadHeaders() http.Header {
	return http.Header{
		"User-Agent": {browserUserAgent},
		"Accept":     {"application/json, application/xml, text/html, */*; q=0.8"},
		"Referer":    {"https://connect.garmin.com/"},
		"Origin":     {"https://connect.garmin.com"},
	}
}

// downsampleRecords selects one record per sample window and builds the
// activity summary. The first record is always included, so a stream shorter
// than one window still yields a point.
func downsampleRecords(records []recordSample, sampleSecs int, activityID int) StreamSummary {
	if len(records) == 0 {
		return StreamSummary{}
	}
	return buildSummary(records, samplePoints(records, sampleSecs), sampleSecs, activityID)
}

// samplePoints converts records to table rows, keeping the first record and
// then the first record at or after each sampleSecs window.
func samplePoints(records []recordSample, sampleSecs int) []StreamPoint {
	points := make([]StreamPoint, 0, len(records))
	points = append(points, newStreamPoint(records[0]))
	next := records[0].Timestamp.Add(time.Duration(sampleSecs) * time.Second)

	for _, r := range records[1:] {
		if r.Timestamp.Before(next) {
			continue
		}
		points = append(points, newStreamPoint(r))
		next = r.Timestamp.Add(time.Duration(sampleSecs) * time.Second)
	}
	return points
}

// newStreamPoint converts one decoded record to a table row at the precision
// the markdown output uses.
func newStreamPoint(r recordSample) StreamPoint {
	return StreamPoint{
		Timestamp:           r.Timestamp.Format(time.RFC3339),
		HeartRate:           r.HeartRate,
		Cadence:             r.Cadence,
		Speed:               roundTo(r.Speed, 3),
		Distance:            roundTo(r.Distance, 1),
		VerticalOscillation: roundTo(r.VerticalOscillation, 1),
		RunningPower:        r.RunningPower,
		GroundContactTime:   roundTo(r.GroundContactTime, 0),
	}
}

// streamStats accumulates aggregate metrics over the sampled points. Cadence,
// running power, and ground contact time average only non-zero points so a
// missing sensor does not drag the average down.
type streamStats struct {
	hrSum        float64
	maxHR        int
	cadenceSum   float64
	cadenceCount int
	maxCadence   int
	powerSum     int
	powerCount   int
	maxPower     int
	gctSum       float64
	gctCount     int
	maxGCT       int
}

// accumulateStreamStats sums the sampled points into aggregate statistics.
func accumulateStreamStats(points []StreamPoint) streamStats {
	var stats streamStats
	for _, p := range points {
		stats.hrSum += float64(p.HeartRate)
		if p.HeartRate > stats.maxHR {
			stats.maxHR = p.HeartRate
		}

		if p.Cadence > 0 {
			stats.cadenceSum += float64(p.Cadence)
			stats.cadenceCount++
			if p.Cadence > stats.maxCadence {
				stats.maxCadence = p.Cadence
			}
		}

		if p.RunningPower > 0 {
			stats.powerSum += p.RunningPower
			stats.powerCount++
			if p.RunningPower > stats.maxPower {
				stats.maxPower = p.RunningPower
			}
		}

		if p.GroundContactTime > 0 {
			stats.gctSum += p.GroundContactTime
			stats.gctCount++
			if gct := int(math.Round(p.GroundContactTime)); gct > stats.maxGCT {
				stats.maxGCT = gct
			}
		}
	}
	return stats
}

// buildSummary combines the sampled points with statistics derived from the
// full record stream.
func buildSummary(records []recordSample, points []StreamPoint, sampleSecs int, activityID int) StreamSummary {
	stats := accumulateStreamStats(points)
	first, last := records[0], records[len(records)-1]

	// FIT record distance is cumulative from the activity start, so the total
	// is the final value — not a sum of the sampled cumulative readings.
	distance := last.Distance
	elevation := last.Elevation
	elapsed := last.Timestamp.Sub(first.Timestamp).Seconds()
	avgSpeed := 0.0
	if elapsed > 0 {
		avgSpeed = roundTo(distance/elapsed, 2)
	}

	avgCadence := 0.0
	if stats.cadenceCount > 0 {
		avgCadence = roundTo(stats.cadenceSum/float64(stats.cadenceCount), 1)
	}

	avgRunningPower := 0
	if stats.powerCount > 0 {
		avgRunningPower = int(math.Round(float64(stats.powerSum) / float64(stats.powerCount)))
	}

	avgGCT := 0.0
	if stats.gctCount > 0 {
		avgGCT = roundTo(stats.gctSum/float64(stats.gctCount), 0)
	}

	return StreamSummary{
		ActivityID:           activityID,
		SampleSecs:           sampleSecs,
		PointCount:           len(points),
		Start:                first.Timestamp,
		End:                  last.Timestamp,
		AvgHR:                roundTo(stats.hrSum/float64(len(points)), 1),
		MaxHR:                stats.maxHR,
		AvgSpeedMPS:          avgSpeed,
		Distance:             roundTo(distance, 1),
		Elevation:            roundTo(elevation, 1),
		AvgCadenceRPM:        avgCadence,
		MaxCadenceRPM:        stats.maxCadence,
		AvgRunningPower:      avgRunningPower,
		MaxRunningPower:      stats.maxPower,
		AvgGroundContactTime: avgGCT,
		MaxGroundContactTime: stats.maxGCT,
		Points:               points,
	}
}

// roundTo rounds v to the given number of decimal places.
func roundTo(v float64, places int) float64 {
	factor := math.Pow10(places)
	return math.Round(v*factor) / factor
}
