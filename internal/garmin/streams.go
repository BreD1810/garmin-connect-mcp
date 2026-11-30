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

func downsampleRecords(records []recordSample, sampleSecs int, activityID int) StreamSummary {
	if len(records) == 0 {
		return StreamSummary{}
	}

	var points []StreamPoint
	var hrSum float64
	var cadenceSum float64
	var gctSum float64
	maxHR := 0
	maxCadence := 0

	last := records[0]
	points = append(points, StreamPoint{Timestamp: last.Timestamp.Format(time.RFC3339), HeartRate: int(last.HeartRate), Cadence: int(last.Cadence), Speed: math.Round(last.Speed*1000) / 1000, Distance: math.Round(last.Distance*10) / 10, VerticalOscillation: math.Round(last.VerticalOscillation*10) / 10, RunningPower: int(last.RunningPower), GroundContactTime: math.Round(last.GroundContactTime)})
	hrSum += float64(last.HeartRate)
	if last.HeartRate > maxHR {
		maxHR = last.HeartRate
	}
	cadenceSum += float64(last.Cadence)
	if last.Cadence > maxCadence {
		maxCadence = last.Cadence
	}
	gctSum += last.GroundContactTime
	next := last.Timestamp.Add(time.Duration(sampleSecs) * time.Second)

	for _, r := range records[1:] {
		if !r.Timestamp.Before(next) {
			p := StreamPoint{Timestamp: r.Timestamp.Format(time.RFC3339), HeartRate: int(r.HeartRate), Cadence: int(r.Cadence), Speed: math.Round(r.Speed*1000) / 1000, Distance: math.Round(r.Distance*10) / 10, VerticalOscillation: math.Round(r.VerticalOscillation*10) / 10, RunningPower: int(r.RunningPower), GroundContactTime: math.Round(r.GroundContactTime)}
			points = append(points, p)
			hrSum += float64(r.HeartRate)
			if r.HeartRate > maxHR {
				maxHR = r.HeartRate
			}
			cadenceSum += float64(r.Cadence)
			if r.Cadence > maxCadence {
				maxCadence = r.Cadence
			}
			gctSum += r.GroundContactTime
			next = r.Timestamp.Add(time.Duration(sampleSecs) * time.Second)
		}
	}

	startTime := records[0].Timestamp
	endTime := records[len(records)-1].Timestamp

	// FIT record distance is cumulative from the activity start, so the total
	// is the final value — not a sum of the sampled cumulative readings.
	distance := records[len(records)-1].Distance
	elevation := records[len(records)-1].Elevation
	elapsed := endTime.Sub(startTime).Seconds()
	avgSpeed := 0.0
	if elapsed > 0 {
		avgSpeed = math.Round(distance/elapsed*100) / 100
	}

	// Calculate average cadence (only if we have valid cadence data, i.e., not all zeros)
	validCadencePoints := 0
	for _, p := range points {
		if p.Cadence > 0 {
			validCadencePoints++
		}
	}
	avgCadence := 0.0
	if validCadencePoints > 0 {
		avgCadence = math.Round(cadenceSum/float64(validCadencePoints)*10) / 10
	}

	// Calculate average running power (only if we have valid power data, i.e., not all zeros)
	validPowerPoints := 0
	powerSum := 0
	for _, p := range points {
		if p.RunningPower > 0 {
			validPowerPoints++
			powerSum += p.RunningPower
		}
	}
	avgRunningPower := 0
	maxRunningPower := 0
	if validPowerPoints > 0 {
		avgRunningPower = int(math.Round(float64(powerSum) / float64(validPowerPoints)))
		for _, p := range points {
			if p.RunningPower > maxRunningPower {
				maxRunningPower = p.RunningPower
			}
		}
	}

	// Calculate average ground contact time (only if we have valid GCT data)
	validGCTPoints := 0
	for _, p := range points {
		if p.GroundContactTime > 0 {
			validGCTPoints++
		}
	}
	avgGCT := 0.0
	maxGCT := 0
	if validGCTPoints > 0 {
		avgGCT = math.Round(gctSum / float64(validGCTPoints))
		for _, p := range points {
			if p.GroundContactTime > float64(maxGCT) {
				maxGCT = int(math.Round(p.GroundContactTime))
			}
		}
	}

	return StreamSummary{ActivityID: activityID, SampleSecs: sampleSecs, PointCount: len(points), Start: startTime, End: endTime, AvgHR: math.Round(hrSum/float64(len(points))*10) / 10, MaxHR: maxHR, AvgSpeedMPS: avgSpeed, Distance: math.Round(distance*10) / 10, Elevation: math.Round(elevation*10) / 10, AvgCadenceRPM: avgCadence, MaxCadenceRPM: maxCadence, AvgRunningPower: avgRunningPower, MaxRunningPower: maxRunningPower, AvgGroundContactTime: avgGCT, MaxGroundContactTime: maxGCT, Points: points}
}
