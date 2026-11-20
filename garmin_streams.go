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
	"github.com/muktihari/fit/kit/datetime"
	"github.com/muktihari/fit/proto"
)

const (
	downloadEndpoint  = "https://personal.connectapi.garmin.com/download-service/files/activity/%d"
	defaultSampleSecs = 60
	maxSampleSecs     = 3600
	streamsTmpPrefix  = "garmin-activity-"
	invalidUint32     = ^uint32(0)
)

var downloadClient = &http.Client{Timeout: 30 * time.Second}

type getActivityStreamsArgs struct {
	ActivityID    int `json:"activity_id" jsonschema:"Garmin Connect activity ID"`
	SampleSeconds int `json:"sample_seconds,omitempty" jsonschema:"downsample every N seconds, default 60s"`
}

type streamPoint struct {
	Timestamp string  `json:"timestamp"`
	HeartRate int     `json:"heart_rate"`
	Speed     float64 `json:"speed_mps"`
	Distance  float64 `json:"distance_m"`
}

type streamSummary struct {
	ActivityID  int           `json:"activity_id"`
	SampleSecs  int           `json:"sample_seconds"`
	PointCount  int           `json:"point_count"`
	Start       time.Time     `json:"start"`
	End         time.Time     `json:"end"`
	AvgHR       float64       `json:"avg_hr_bpm"`
	MaxHR       int           `json:"max_hr_bpm"`
	AvgSpeedMPS float64       `json:"avg_speed_mps"`
	Distance    float64       `json:"distance_m"`
	Points      []streamPoint `json:"points"`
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

	tmp, err := os.CreateTemp("", streamsTmpPrefix)
	if err != nil {
		return nil, nil, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	dbgSize, _ := io.Copy(tmp, resp.Body)
	os.Stderr.WriteString(fmt.Sprintf("DEBUG: Downloaded %d bytes for activity %d\n", dbgSize, args.ActivityID))
	tmp.Close()

	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read temp file: %w", err)
	}
	fitBytes := data
	os.Stderr.WriteString(fmt.Sprintf("DEBUG: fitBytes length = %d bytes\n", len(fitBytes)))

	gzipMagic := []byte{0x1f, 0x8b}
	zipMagic := []byte{0x50, 0x4b}

	if bytes.HasPrefix(data, gzipMagic) {
		os.Stderr.WriteString("DEBUG: Response appears to be gzip compressed, decompressing...\n")
		gunzipped, err := gunzip(data)
		if err != nil {
			return nil, nil, fmt.Errorf("decompress fit file: %w", err)
		}
		fitBytes = gunzipped
		os.Stderr.WriteString(fmt.Sprintf("DEBUG: After decompression, length=%d bytes\n", len(fitBytes)))
	} else if bytes.HasPrefix(data, zipMagic) {
		os.Stderr.WriteString("DEBUG: Response appears to be a ZIP archive\n")
		fitBytes, err = readFitFromZip(data)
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

			for _, msg := range fit.Messages {
				if msg.Num == 219 {
					rs, ok := extractRecord(&msg)
					if ok {
						rawRecords = append(rawRecords, rs)
						os.Stderr.WriteString(fmt.Sprintf("DEBUG: Extracted record at %s HR=%d Speed=%.1f Distance=%.0f\n", rs.Timestamp.Format(time.RFC3339), rs.HeartRate, rs.Speed, rs.Distance))
					}
				}
			}
		}
		os.Stderr.WriteString(fmt.Sprintf("DEBUG: Decoding complete, found %d record stream messages\n", len(rawRecords)))
		os.Stderr.WriteString(fmt.Sprintf("DEBUG: Checking for message Num 219 in FIT file...\n"))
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
	Timestamp time.Time
	HeartRate int
	Speed     float64
	Distance  float64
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

func extractRecord(mesg *proto.Message) (recordSample, bool) {
	v := mesg.FieldValueByNum(18)
	if v.Type() == 0 {
		return recordSample{}, false
	}
	tsRaw, _ := v.Any().(uint32)
	if tsRaw == invalidUint32 {
		return recordSample{}, false
	}
	ts := datetime.ToTime(tsRaw)

	hr := 0
	if v := mesg.FieldValueByNum(10); v.Type() != 0 {
		switch x := v.Any().(type) {
		case uint8:
			hr = int(x)
		case int16:
			hr = int(x)
		case uint16:
			hr = int(x)
		case int32:
			hr = int(x)
		}
	}

	speed := 0.0
	if v := mesg.FieldValueByNum(25); v.Type() != 0 {
		switch x := v.Any().(type) {
		case uint32:
			speed = float64(x) / 1000.0
		case int32:
			speed = float64(x) / 1000.0
		case float32:
			speed = float64(x)
		case float64:
			speed = x
		}
	}

	distance := 0.0
	if v := mesg.FieldValueByNum(2); v.Type() != 0 {
		switch x := v.Any().(type) {
		case uint32:
			distance = float64(x)
		case int32:
			distance = float64(x)
		case float32:
			distance = float64(x)
		case float64:
			distance = x
		}
	}

	return recordSample{Timestamp: ts, HeartRate: hr, Speed: speed, Distance: distance}, true
}

func downsampleRecords(records []recordSample, sampleSecs int, activityID int) streamSummary {
	if len(records) == 0 {
		return streamSummary{}
	}

	var points []streamPoint
	var hrSum float64
	maxHR := 0
	totalDistance := 0.0

	last := records[0]
	points = append(points, streamPoint{Timestamp: last.Timestamp.Format(time.RFC3339), HeartRate: int(last.HeartRate), Speed: math.Round(last.Speed*1000) / 1000, Distance: math.Round(last.Distance*10) / 10})
	hrSum += float64(last.HeartRate)
	if last.HeartRate > maxHR {
		maxHR = last.HeartRate
	}
	totalDistance += last.Distance

	interval := time.Duration(sampleSecs) * time.Second
	next := last.Timestamp.Add(interval)

	for _, r := range records[1:] {
		if !r.Timestamp.Before(next) {
			p := streamPoint{Timestamp: r.Timestamp.Format(time.RFC3339), HeartRate: int(r.HeartRate), Speed: math.Round(r.Speed*1000) / 1000, Distance: math.Round(r.Distance*10) / 10}
			points = append(points, p)
			hrSum += float64(r.HeartRate)
			if r.HeartRate > maxHR {
				maxHR = r.HeartRate
			}
			totalDistance += r.Distance
			next = r.Timestamp.Add(interval)
		}
	}

	startTime := records[0].Timestamp
	endTime := records[len(records)-1].Timestamp

	return streamSummary{ActivityID: activityID, SampleSecs: sampleSecs, PointCount: len(points), Start: startTime, End: endTime, AvgHR: math.Round(hrSum/float64(len(points))*10) / 10, MaxHR: maxHR, AvgSpeedMPS: math.Round(totalDistance / endTime.Sub(startTime).Seconds()), Distance: math.Round(totalDistance*10) / 10, Points: points}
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
	sb.WriteString(fmt.Sprintf("- **Avg Speed:** %.2f m/s | **Distance:** %.1f km\n", s.AvgSpeedMPS, s.Distance/1000.0))
	sb.WriteString("\n### Downsampled Records\n\n")
	sb.WriteString("| Time (UTC) | HR (bpm) | Speed (m/s) | Distance (m) |\n")
	sb.WriteString("|---|---|---|---|\n")
	for _, p := range s.Points {
		sb.WriteString(fmt.Sprintf("| %s | %d | %.3f | %.0f |\n", p.Timestamp, p.HeartRate, p.Speed, p.Distance))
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

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
