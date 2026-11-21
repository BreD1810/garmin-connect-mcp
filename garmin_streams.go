// garmin_streams.go - implements get_activity_streams MCP tool for downloading
// and decoding Garmin FIT activity record streams.
package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/muktihari/fit/decoder"
	"github.com/muktihari/fit/profile/basetype"
	"github.com/muktihari/fit/profile/mesgdef"
	"github.com/muktihari/fit/profile/typedef"
	"github.com/muktihari/fit/proto"
)

const (
	downloadEndpoint  = "https://personal.connectapi.garmin.com/download-service/files/activity/%d"
	defaultSampleSecs = 60
	maxSampleSecs     = 3600
)

var downloadClient = &http.Client{Timeout: 30 * time.Second}

type getActivityStreamsArgs struct {
	ActivityID    int `json:"activity_id" jsonschema:"Garmin Connect activity ID"`
	SampleSeconds int `json:"sample_seconds,omitempty" jsonschema:"downsample every N seconds, default 60s"`
}

type streamPoint struct {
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

type streamSummary struct {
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
	Points               []streamPoint `json:"points"`
}

func getActivityStreams(ctx context.Context, _ *mcp.CallToolRequest, args getActivityStreamsArgs) (*mcp.CallToolResult, any, error) {
	sampleSecs := args.SampleSeconds
	if sampleSecs <= 0 {
		sampleSecs = defaultSampleSecs
	}
	if sampleSecs > maxSampleSecs {
		sampleSecs = maxSampleSecs
	}

	token, err := getTokenWithCache(ctx)
	if err != nil {
		return nil, nil, err
	}

	endpoint := fmt.Sprintf(downloadEndpoint, args.ActivityID)
	resp, err := makeDownloadRequest(ctx, endpoint, token, nil, downloadClient)
	if err != nil {
		return nil, nil, fmt.Errorf("download activity %d: %w", args.ActivityID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		os.Stderr.WriteString(fmt.Sprintf("DEBUG: Download failed with status=%s and body=%s\n", resp.Status, string(body)))
		return nil, nil, fmt.Errorf("download activity %d failed: %s (body: %s)", args.ActivityID, resp.Status, string(body))
	}

	fitBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("read response body: %w", err)
	}

	os.Stderr.WriteString(fmt.Sprintf("DEBUG: Downloaded %d bytes for activity %d\n", len(fitBytes), args.ActivityID))

	gzipMagic := []byte{0x1f, 0x8b}
	zipMagic := []byte{0x50, 0x4B}

	if bytes.HasPrefix(fitBytes, gzipMagic) {
		os.Stderr.WriteString("DEBUG: Response appears to be gzip compressed, decompressing...\n")
		gunzipped, err := gunzip(fitBytes)
		if err != nil {
			return nil, nil, fmt.Errorf("decompress fit file: %w", err)
		}
		fitBytes = gunzipped
		os.Stderr.WriteString(fmt.Sprintf("DEBUG: After decompression, length=%d bytes\n", len(fitBytes)))
	} else if bytes.HasPrefix(fitBytes, zipMagic) {
		os.Stderr.WriteString("DEBUG: Response appears to be a ZIP archive\n")
		fitBytes, err = readFitFromZip(fitBytes)
		if err != nil {
			return nil, nil, fmt.Errorf("extract fit from zip: %w", err)
		}
	} else {
		os.Stderr.WriteString("DEBUG: Response is not gzip or ZIP (likely raw FIT), proceeding with decode...\n")
	}

	var rawRecords []recordSample
	if len(fitBytes) > 0 {
		dec := decoder.New(bytes.NewReader(fitBytes))
		os.Stderr.WriteString(fmt.Sprintf("DEBUG: FIT decoder created, starting decode\n"))
		for dec.Next() {
			fit, err := dec.Decode()
			if err != nil {
				return nil, nil, fmt.Errorf("decode fit: %w", err)
			}

			for i := range fit.Messages {
				msg := &fit.Messages[i]
				if msg.Num != typedef.MesgNumRecord {
					continue
				}
				if rs, ok := extractRecord(msg); ok {
					rawRecords = append(rawRecords, rs)
				}
			}
		}
		os.Stderr.WriteString(fmt.Sprintf("DEBUG: Decoding complete, found %d record stream messages (MesgNumRecord=%d)\n", len(rawRecords), typedef.MesgNumRecord))
	} else {
		os.Stderr.WriteString("DEBUG: No FIT bytes to decode\n")
	}

	if len(rawRecords) == 0 {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("No record stream found for activity %d.", args.ActivityID)}}}, nil, nil
	}

	os.Stderr.WriteString(fmt.Sprintf("DEBUG: Found %d records to downsample\n", len(rawRecords)))
	summary := downsampleRecords(rawRecords, sampleSecs, args.ActivityID)
	text := renderStreamsMarkdown(&summary)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, summary, nil
}

type recordSample struct {
	Timestamp           time.Time
	HeartRate           int
	Cadence             int
	Speed               float64
	Distance            float64
	Elevation           float64
	VerticalOscillation float64
	RunningPower        int
	GroundContactTime   float64
}

func readFitFromZip(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	var target []byte
	for _, f := range zr.File {
		if !strings.HasSuffix(strings.ToLower(f.Name), ".fit") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open zip entry %q: %w", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("read zip entry %q: %w", f.Name, err)
		}
		target = b
		break
	}
	if target == nil {
		return nil, fmt.Errorf("zip archive contains no .fit file")
	}
	os.Stderr.WriteString(fmt.Sprintf("DEBUG: Extracted FIT file from ZIP, length=%d bytes\n", len(target)))
	return target, nil
}

// extractRecord converts a FIT record message (typedef.MesgNumRecord) into a
// recordSample using the generated mesgdef.Record decoder, which owns the
// profile's field numbers, scales, and invalid-value sentinels.
// It returns false only when the message has no usable timestamp.
// Note: Field 7 is used for both cadence (uint8) and running power (uint16).
// Garmin automatically populates the appropriate field based on sport type.
func extractRecord(mesg *proto.Message) (recordSample, bool) {
	r := mesgdef.NewRecord(mesg)
	if r.Timestamp.IsZero() {
		// Absent or 0xFFFFFFFF timestamp; datetime.ToTime maps both to zero time.
		return recordSample{}, false
	}

	hr := 0
	if r.HeartRate != basetype.Uint8Invalid {
		hr = int(r.HeartRate)
	}

	// Cadence: field 7, uint8, units: rpm (cycling only).
	// In Garmin FIT protocol:
	// - 0 (Uint8zInvalid) typically means "no cadence data" or field absent
	// - Some devices may not report cadence at all (field value = 0)
	// We treat 0 as missing/no cadence data.
	cadence := 0
	if r.Cadence != basetype.Uint8zInvalid {
		cadence = int(r.Cadence)
	}

	// Prefer enhanced_altitude (field 253, scale 5, offset 500) over altitude (field 19);
	// both scaled helpers return NaN when the field is absent or invalid.
	elevation := 0.0
	if v := r.EnhancedAltitudeScaled(); !math.IsNaN(v) {
		elevation = v
	} else if v := r.AltitudeScaled(); !math.IsNaN(v) {
		elevation = v
	}

	// Prefer enhanced_speed (field 73, scale 1000) over speed (field 6, scale 1000);
	// both scaled helpers return NaN when the field is absent or invalid.
	speed := 0.0
	if v := r.EnhancedSpeedScaled(); !math.IsNaN(v) {
		speed = v
	} else if v := r.SpeedScaled(); !math.IsNaN(v) {
		speed = v
	}

	distance := 0.0
	if v := r.DistanceScaled(); !math.IsNaN(v) {
		distance = v
	}

	// Vertical oscillation (field 254, scale 10, units: mm)
	verticalOscillation := 0.0
	if v := r.VerticalOscillationScaled(); !math.IsNaN(v) {
		verticalOscillation = v
	}

	// Running power: field 7 can be used for cadence (uint8) or running power (uint16).
	// The muktihari/fit library provides both r.Cadence and r.Power.
	// - r.Cadence is uint8, valid when present, units: rpm
	// - r.Power is uint16, valid when present, units: watts
	// Garmin automatically populates the correct field based on sport type.
	runningPower := 0
	if r.Power != basetype.Uint16Invalid {
		runningPower = int(r.Power)
	}

	// Ground contact time (stance time): field 41, scale 10, units: milliseconds.
	// Returns NaN when absent or invalid.
	groundContactTime := 0.0
	if v := r.StanceTimeScaled(); !math.IsNaN(v) {
		groundContactTime = v
	}

	return recordSample{Timestamp: r.Timestamp, HeartRate: hr, Cadence: cadence, Speed: speed, Distance: distance, Elevation: elevation, VerticalOscillation: verticalOscillation, RunningPower: runningPower, GroundContactTime: groundContactTime}, true
}

func downsampleRecords(records []recordSample, sampleSecs int, activityID int) streamSummary {
	if len(records) == 0 {
		return streamSummary{}
	}

	var points []streamPoint
	var hrSum float64
	var cadenceSum float64
	var gctSum float64
	maxHR := 0
	maxCadence := 0

	last := records[0]
	points = append(points, streamPoint{Timestamp: last.Timestamp.Format(time.RFC3339), HeartRate: int(last.HeartRate), Cadence: int(last.Cadence), Speed: math.Round(last.Speed*1000) / 1000, Distance: math.Round(last.Distance*10) / 10, VerticalOscillation: math.Round(last.VerticalOscillation*10) / 10, RunningPower: int(last.RunningPower), GroundContactTime: math.Round(last.GroundContactTime)})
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
			p := streamPoint{Timestamp: r.Timestamp.Format(time.RFC3339), HeartRate: int(r.HeartRate), Cadence: int(r.Cadence), Speed: math.Round(r.Speed*1000) / 1000, Distance: math.Round(r.Distance*10) / 10, VerticalOscillation: math.Round(r.VerticalOscillation*10) / 10, RunningPower: int(r.RunningPower), GroundContactTime: math.Round(r.GroundContactTime)}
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

	return streamSummary{ActivityID: activityID, SampleSecs: sampleSecs, PointCount: len(points), Start: startTime, End: endTime, AvgHR: math.Round(hrSum/float64(len(points))*10) / 10, MaxHR: maxHR, AvgSpeedMPS: avgSpeed, Distance: math.Round(distance*10) / 10, Elevation: math.Round(elevation*10) / 10, AvgCadenceRPM: avgCadence, MaxCadenceRPM: maxCadence, AvgRunningPower: avgRunningPower, MaxRunningPower: maxRunningPower, AvgGroundContactTime: avgGCT, MaxGroundContactTime: maxGCT, Points: points}
}

func renderStreamsMarkdown(s *streamSummary) string {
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
	sb.WriteString("\n### Downsampled Records\n\n")
	sb.WriteString("| Time (UTC) | HR (bpm) | Cadence (rpm) | Speed (m/s) | Distance (m) | Altitude (m) | Running Power (W) | GCT (ms) |\n")
	sb.WriteString("|---|---|---|---|---|---|---|---|\n")
	for _, p := range s.Points {
		cadenceCol := "n/a"
		if p.Cadence > 0 {
			cadenceCol = fmt.Sprintf("%d", p.Cadence)
		}
		powerCol := "n/a"
		if p.RunningPower > 0 {
			powerCol = fmt.Sprintf("%d", p.RunningPower)
		}
		gctCol := "n/a"
		if p.GroundContactTime > 0 {
			gctCol = fmt.Sprintf("%.0f", p.GroundContactTime)
		}
		sb.WriteString(fmt.Sprintf("| %s | %d | %s | %.3f | %.0f | %.0f | %s | %s |\n", p.Timestamp, p.HeartRate, cadenceCol, p.Speed, p.Distance, p.Elevation, powerCol, gctCol))
	}
	sb.WriteString("\nThe full downsampled series is also returned as structured JSON in the tool result.")
	return sb.String()
}

func makeDownloadRequest(ctx context.Context, endpoint string, jwtToken string, headers http.Header, client *http.Client) (*http.Response, error) {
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
	if len(headers) > 0 {
		for k, v := range headers {
			req.Header[k] = v
		}
	}
	return client.Do(req)
}

func gunzip(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	var buf bytes.Buffer
	if _, err := buf.ReadFrom(reader); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
