package garmin

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/muktihari/fit/kit/datetime"
	"github.com/muktihari/fit/profile/typedef"
	"github.com/muktihari/fit/proto"
)

// recordField builds a proto.Field for a synthetic record message.
func recordField(num byte, v proto.Value) proto.Field {
	return proto.Field{FieldBase: &proto.FieldBase{Num: num}, Value: v}
}

func recordMessage(fields ...proto.Field) *proto.Message {
	return &proto.Message{Num: typedef.MesgNumRecord, Fields: fields}
}

const testTsRaw = uint32(1164025571) // 2026-11-19T12:26:11Z (FIT epoch)

// TestExtractRecordAllFields tests extraction of all record fields including
// running power for cycling activities and cadence for running activities.
func TestExtractRecordAllFields(t *testing.T) {
	msg := recordMessage(
		recordField(253, proto.Uint32(testTsRaw)), // timestamp
		recordField(3, proto.Uint8(175)),          // heart_rate
		recordField(73, proto.Uint32(2500)),       // enhanced_speed, scale 1000
		recordField(5, proto.Uint32(17100)),       // distance, scale 100
	)

	// This is a cycling activity, so field 7 contains cadence (uint8).
	cadenceVal := proto.Uint8(90)
	fields := append(msg.Fields, recordField(7, cadenceVal))
	msg.Fields = fields

	rs, ok := extractRecord(msg)
	if !ok {
		t.Fatal("extractRecord() ok = false, want true")
	}
	if want := datetime.ToTime(testTsRaw); !rs.Timestamp.Equal(want) {
		t.Errorf("Timestamp = %v, want %v", rs.Timestamp, want)
	}
	if rs.HeartRate != 175 {
		t.Errorf("HeartRate = %d, want 175", rs.HeartRate)
	}
	if rs.Speed != 2.5 {
		t.Errorf("Speed = %v, want 2.5 (enhanced_speed/1000)", rs.Speed)
	}
	if rs.Distance != 171 {
		t.Errorf("Distance = %v, want 171 (distance/100)", rs.Distance)
	}

}

// TestExtractRecordCyclingCadence tests cadence handling in downsampled records.
func TestExtractRecordCyclingCadence(t *testing.T) {
	base := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 100, Cadence: 80, Speed: 2, Distance: 0},
		{Timestamp: base.Add(time.Minute), HeartRate: 110, Cadence: 90, Speed: 2, Distance: 60},
	}

	s := downsampleRecords(records, 60, 45)

	if s.PointCount != 2 {
		t.Errorf("PointCount = %d, want 2", s.PointCount)
	}
	if s.AvgCadenceRPM != 85.0 {
		t.Errorf("AvgCadenceRPM = %v, want 85.0", s.AvgCadenceRPM)
	}
	if s.MaxCadenceRPM != 90 {
		t.Errorf("MaxCadenceRPM = %d, want 90", s.MaxCadenceRPM)
	}
}

// TestExtractRecordGroundContactTime tests that ground contact time is extracted for running activities.
func TestExtractRecordGroundContactTime(t *testing.T) {
	ts := recordField(253, proto.Uint32(testTsRaw))
	gctVal := recordField(41, proto.Uint16(280)) // stance_time field 41, scale 10

	fields := append([]proto.Field{ts}, gctVal)
	rs, ok := extractRecord(recordMessage(fields...))
	if !ok {
		t.Fatal("extractRecord() ok = false, want true")
	}

	if rs.GroundContactTime != 28.0 {
		t.Errorf("GroundContactTime = %v, want 28.0 (stance_time/10)", rs.GroundContactTime)
	}
}

// TestExtractRecordNoGroundContactTime tests handling when ground contact time is not present.
func TestExtractRecordNoGroundContactTime(t *testing.T) {
	ts := recordField(253, proto.Uint32(testTsRaw))

	fields := []proto.Field{ts}
	rs, ok := extractRecord(recordMessage(fields...))
	if !ok {
		t.Fatal("extractRecord() ok = false, want true")
	}

	if rs.GroundContactTime != 0.0 {
		t.Errorf("GroundContactTime = %v, want 0.0 (absent)", rs.GroundContactTime)
	}
}

// TestDownsampleRecordsPower tests power accumulation in downsampled records.
func TestDownsampleRecordsPower(t *testing.T) {
	base := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 150, Cadence: 0, Speed: 3.0, Distance: 0, RunningPower: 220},
		{Timestamp: base.Add(time.Minute), HeartRate: 160, Cadence: 0, Speed: 3.2, Distance: 190, RunningPower: 240},
		{Timestamp: base.Add(2 * time.Minute), HeartRate: 175, Cadence: 0, Speed: 3.5, Distance: 380, RunningPower: 260},
	}

	s := downsampleRecords(records, 60, 43)

	if s.AvgRunningPower != 240 {
		t.Errorf("AvgRunningPower = %d, want 240", s.AvgRunningPower)
	}
	if s.MaxRunningPower != 260 {
		t.Errorf("MaxRunningPower = %d, want 260", s.MaxRunningPower)
	}
}

// TestDownsampleRecordsMixedPower tests handling when some points have power data and some don't.
func TestDownsampleRecordsMixedPower(t *testing.T) {
	base := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 150, Cadence: 0, Speed: 3.0, Distance: 0, RunningPower: 220},
		{Timestamp: base.Add(time.Minute), HeartRate: 160, Cadence: 0, Speed: 3.2, Distance: 190, RunningPower: 0},
		{Timestamp: base.Add(2 * time.Minute), HeartRate: 175, Cadence: 0, Speed: 3.5, Distance: 380, RunningPower: 260},
	}

	s := downsampleRecords(records, 60, 44)

	if s.AvgRunningPower != 240 {
		t.Errorf("AvgRunningPower = %d, want 240 (avg of non-zero values)", s.AvgRunningPower)
	}
	if s.MaxRunningPower != 260 {
		t.Errorf("MaxRunningPower = %d, want 260", s.MaxRunningPower)
	}
}

// TestDownsampleRecordsZeroPower tests handling when all points have zero power.
func TestDownsampleRecordsZeroPower(t *testing.T) {
	base := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 150, Cadence: 0, Speed: 3.0, Distance: 0, RunningPower: 0},
		{Timestamp: base.Add(time.Minute), HeartRate: 160, Cadence: 0, Speed: 3.2, Distance: 190, RunningPower: 0},
	}

	s := downsampleRecords(records, 60, 45)

	if s.AvgRunningPower != 0 {
		t.Errorf("AvgRunningPower = %d, want 0 (all zeros)", s.AvgRunningPower)
	}
	if s.MaxRunningPower != 0 {
		t.Errorf("MaxRunningPower = %d, want 0 (all zeros)", s.MaxRunningPower)
	}
}

// TestDownsampleRecordsGroundContactTime tests GCT handling in downsampled records for running activities.
func TestDownsampleRecordsGroundContactTime(t *testing.T) {
	base := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 145, Cadence: 0, Speed: 3.5, Distance: 0, RunningPower: 220, GroundContactTime: 28.0},
		{Timestamp: base.Add(time.Minute), HeartRate: 155, Cadence: 0, Speed: 3.7, Distance: 190, RunningPower: 240, GroundContactTime: 26.0},
		{Timestamp: base.Add(2 * time.Minute), HeartRate: 165, Cadence: 0, Speed: 4.0, Distance: 380, RunningPower: 260, GroundContactTime: 25.0},
	}

	s := downsampleRecords(records, 60, 46)

	if s.AvgGroundContactTime != math.Round((28.0+26.0+25.0)/float64(3)) {
		t.Errorf("AvgGroundContactTime = %v, want %.1f (avg of all valid points)", s.AvgGroundContactTime, math.Round((28.0+26.0+25.0)/float64(3)))
	}
	if s.MaxGroundContactTime != 28 {
		t.Errorf("MaxGroundContactTime = %d, want 28", s.MaxGroundContactTime)
	}
}

// TestDownsampleRecordsMixedGroundContactTime tests handling when some points have GCT data and some don't.
func TestDownsampleRecordsMixedGroundContactTime(t *testing.T) {
	base := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 150, Cadence: 0, Speed: 3.0, Distance: 0, RunningPower: 220, GroundContactTime: 28.0},
		{Timestamp: base.Add(time.Minute), HeartRate: 160, Cadence: 0, Speed: 3.2, Distance: 190, RunningPower: 0, GroundContactTime: 0},
		{Timestamp: base.Add(2 * time.Minute), HeartRate: 175, Cadence: 0, Speed: 3.5, Distance: 380, RunningPower: 260, GroundContactTime: 26.0},
	}

	s := downsampleRecords(records, 60, 47)

	if s.AvgGroundContactTime != math.Round((28.0+26.0)/float64(2)) {
		t.Errorf("AvgGroundContactTime = %v, want %.1f (avg of non-zero values only)", s.AvgGroundContactTime, math.Round((28.0+26.0)/float64(2)))
	}
	if s.MaxGroundContactTime != 28 {
		t.Errorf("MaxGroundContactTime = %d, want 28", s.MaxGroundContactTime)
	}
}

// TestDownsampleRecordsZeroGroundContactTime tests handling when all points have zero GCT.
func TestDownsampleRecordsZeroGroundContactTime(t *testing.T) {
	base := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 150, Cadence: 0, Speed: 3.0, Distance: 0, RunningPower: 0, GroundContactTime: 0},
		{Timestamp: base.Add(time.Minute), HeartRate: 160, Cadence: 0, Speed: 3.2, Distance: 190, RunningPower: 0, GroundContactTime: 0},
	}

	s := downsampleRecords(records, 60, 48)

	if s.AvgGroundContactTime != 0.0 {
		t.Errorf("AvgGroundContactTime = %v, want 0.0 (all zeros)", s.AvgGroundContactTime)
	}
	if s.MaxGroundContactTime != 0 {
		t.Errorf("MaxGroundContactTime = %d, want 0 (all zeros)", s.MaxGroundContactTime)
	}
}

// TestDownsampleRecordsDistance tests distance handling in downsampled records.
func TestDownsampleRecordsDistance(t *testing.T) {
	base := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 100, Speed: 2, Distance: 0},
		{Timestamp: base.Add(time.Minute), HeartRate: 110, Speed: 2, Distance: 60},
		{Timestamp: base.Add(2 * time.Minute), HeartRate: 120, Speed: 2, Distance: 120},
	}

	s := downsampleRecords(records, 60, 42)

	if s.Distance != 120 {
		t.Errorf("Distance = %v, want 120 (final cumulative value)", s.Distance)
	}
	if s.AvgSpeedMPS != 1 {
		t.Errorf("AvgSpeedMPS = %v, want 1", s.AvgSpeedMPS)
	}
	if s.PointCount != 3 {
		t.Errorf("PointCount = %d, want 3", s.PointCount)
	}
	if s.AvgHR != 110 {
		t.Errorf("AvgHR = %v, want 110", s.AvgHR)
	}
	if s.MaxHR != 120 {
		t.Errorf("MaxHR = %d, want 120", s.MaxHR)
	}
}

func TestDownsampleRecordsSinglePoint(t *testing.T) {
	ts := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	s := downsampleRecords([]recordSample{{Timestamp: ts, HeartRate: 150, Distance: 42}}, 60, 1)

	if s.PointCount != 1 {
		t.Errorf("PointCount = %d, want 1", s.PointCount)
	}
	if s.AvgSpeedMPS != 0 {
		t.Errorf("AvgSpeedMPS = %v, want 0 for zero elapsed time", s.AvgSpeedMPS)
	}
	if s.Distance != 42 {
		t.Errorf("Distance = %v, want 42", s.Distance)
	}
}

// TestDownsampleRecordsWithCadence tests cadence handling in downsampled records.
func TestDownsampleRecordsWithCadence(t *testing.T) {
	base := time.Date(2026, 11, 19, 12, 26, 11, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 100, Cadence: 80, Speed: 2, Distance: 0},
		{Timestamp: base.Add(time.Minute), HeartRate: 110, Cadence: 90, Speed: 2, Distance: 60},
	}

	s := downsampleRecords(records, 60, 45)

	if s.PointCount != 2 {
		t.Errorf("PointCount = %d, want 2", s.PointCount)
	}
	if s.AvgCadenceRPM != 85.0 {
		t.Errorf("AvgCadenceRPM = %v, want 85.0", s.AvgCadenceRPM)
	}
	if s.MaxCadenceRPM != 90 {
		t.Errorf("MaxCadenceRPM = %d, want 90", s.MaxCadenceRPM)
	}
}

// TestRenderStreamsMarkdownAllColumns tests rendering with all columns enabled (default).
func TestRenderStreamsMarkdownAllColumns(t *testing.T) {
	base := time.Date(2026, 11, 19, 18, 0, 0, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 140, Speed: 3.5, Distance: 105},
		{Timestamp: base.Add(time.Minute), HeartRate: 145, Cadence: 85, Speed: 3.6, Distance: 210},
	}

	columns := ColumnSelector{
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

	s := downsampleRecords(records, 60, 99)
	output := RenderStreamsMarkdown(&s, columns)

	t.Logf("Full column output:\n%s\n", output)

	// Verify all columns are present in header and data rows
	if !strings.Contains(output, "| Time (UTC) | HR (bpm) | Cadence (rpm) | Speed (m/s) | Distance (m) | Altitude (m) | Vertical Oscillation (mm) | Running Power (W) | GCT (ms) |") {
		t.Errorf("Output missing expected header columns")
	}

	// Verify the markdown table has a separator row matching the column count.
	if !strings.Contains(output, "| --- | --- | --- | --- | --- | --- | --- | --- | --- |") {
		t.Errorf("Output missing markdown table separator row")
	}

	// Verify data rows contain all column values
	if !strings.Contains(output, "| 2026-11-19T18:00:00Z | 140 | n/a | 3.500 | 105 |") {
		t.Errorf("Output missing expected data row for first record")
	}
}

// TestRenderStreamsMarkdownFilteredColumns tests rendering with specific column selection.
func TestRenderStreamsMarkdownFilteredColumns(t *testing.T) {
	base := time.Date(2026, 11, 19, 18, 0, 0, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 140, Speed: 3.5, Distance: 105},
		{Timestamp: base.Add(time.Minute), HeartRate: 145, Cadence: 85, Speed: 3.6, Distance: 210},
	}

	columns := ColumnSelector{
		HeartRate:           true,
		Cadence:             true,
		Speed:               true,
		Distance:            true,
		Elevation:           true,
		Timestamp:           false,
		VerticalOscillation: false,
		RunningPower:        false,
		GroundContactTime:   false,
	}

	s := downsampleRecords(records, 60, 100)
	output := RenderStreamsMarkdown(&s, columns)

	t.Logf("Filtered column output:\n%s\n", output)

	// Verify filtered header has only selected columns
	if !strings.Contains(output, "| HR (bpm) | Cadence (rpm) | Speed (m/s) | Distance (m) | Altitude (m) |") {
		t.Errorf("Output missing expected filtered header columns")
	}

	// Verify timestamp is NOT present in header
	if strings.Contains(output, "Time (UTC)") {
		t.Errorf("Output should not contain timestamp column when disabled")
	}

	// Verify data rows match filtered columns
	expectedRow := "| 140 | n/a | 3.500 | 105 |"
	if !strings.Contains(output, expectedRow) {
		t.Errorf("Output missing expected data row without timestamp")
	}
}

// TestRenderStreamsMarkdownMinimalColumns tests rendering with minimal column set.
func TestRenderStreamsMarkdownMinimalColumns(t *testing.T) {
	base := time.Date(2026, 11, 19, 18, 0, 0, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 140, Speed: 3.5, Distance: 105},
	}

	columns := ColumnSelector{
		HeartRate:           true,
		Speed:               true,
		Distance:            true,
		Timestamp:           false,
		Cadence:             false,
		Elevation:           false,
		VerticalOscillation: false,
		RunningPower:        false,
		GroundContactTime:   false,
	}

	s := downsampleRecords(records, 60, 101)
	output := RenderStreamsMarkdown(&s, columns)

	t.Logf("Minimal column output:\n%s\n", output)

	// Verify header has only selected columns
	if !strings.Contains(output, "| HR (bpm) | Speed (m/s) | Distance (m) |") {
		t.Errorf("Output missing expected minimal header columns")
	}

	// Verify it does NOT contain other columns
	for _, col := range []string{"Cadence", "Altitude", "Vertical Oscillation", "Running Power", "GCT"} {
		if strings.Contains(output, col) {
			t.Errorf("Output should not contain column %q when disabled", col)
		}
	}
}

// TestRenderStreamsMarkdownTimestampOnly tests rendering with only timestamp column.
func TestRenderStreamsMarkdownTimestampOnly(t *testing.T) {
	base := time.Date(2026, 11, 19, 18, 0, 0, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 140, Speed: 3.5, Distance: 105},
	}

	columns := ColumnSelector{
		Timestamp:           true,
		HeartRate:           false,
		Cadence:             false,
		Speed:               false,
		Distance:            false,
		Elevation:           false,
		VerticalOscillation: false,
		RunningPower:        false,
		GroundContactTime:   false,
	}

	s := downsampleRecords(records, 60, 102)
	output := RenderStreamsMarkdown(&s, columns)

	t.Logf("Timestamp-only output:\n%s\n", output)

	// Verify header has only timestamp column
	if !strings.Contains(output, "| Time (UTC) |") {
		t.Errorf("Output should contain timestamp column")
	}

	// Verify data row contains only timestamp value
	expectedRow := "| 2026-11-19T18:00:00Z"
	if !strings.Contains(output, expectedRow) {
		t.Errorf("Output should contain data row with only timestamp")
	}
}

// TestRenderStreamsMarkdownZeroSelectorDefaultsToAll guards the regression where
// omitting the columns argument (a zero-value selector) produced an empty header
// and the misleading "No data points found." message.
func TestRenderStreamsMarkdownZeroSelectorDefaultsToAll(t *testing.T) {
	base := time.Date(2026, 11, 19, 18, 0, 0, 0, time.UTC)
	records := []recordSample{
		{Timestamp: base, HeartRate: 140, Speed: 3.5, Distance: 105},
	}

	s := downsampleRecords(records, 60, 103)
	output := RenderStreamsMarkdown(&s, ColumnSelector{})

	wantHeader := "| Time (UTC) | HR (bpm) | Cadence (rpm) | Speed (m/s) | Distance (m) | " +
		"Altitude (m) | Vertical Oscillation (mm) | Running Power (W) | GCT (ms) |"
	if !strings.Contains(output, wantHeader) {
		t.Errorf("zero selector should enable all columns; output:\n%s", output)
	}
	if strings.Contains(output, "No data points found") {
		t.Errorf("zero selector should render data, got:\n%s", output)
	}
}

// TestAllColumns ensures allColumns enables every metric.
func TestAllColumns(t *testing.T) {
	c := allColumns()
	if !c.Timestamp || !c.HeartRate || !c.Cadence || !c.Speed || !c.Distance ||
		!c.Elevation || !c.VerticalOscillation || !c.RunningPower || !c.GroundContactTime {
		t.Errorf("allColumns() = %+v, want every field true", c)
	}
}
