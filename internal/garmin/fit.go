package garmin

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/muktihari/fit/decoder"
	"github.com/muktihari/fit/profile/basetype"
	"github.com/muktihari/fit/profile/mesgdef"
	"github.com/muktihari/fit/profile/typedef"
	"github.com/muktihari/fit/proto"
)

// recordSample is one decoded FIT record message before downsampling.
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

// decompressFIT unwraps gzip and ZIP containers, returning the raw FIT
// payload. Data that is neither is assumed to be FIT already.
func decompressFIT(data []byte) ([]byte, error) {
	gzipMagic := []byte{0x1f, 0x8b}
	zipMagic := []byte{0x50, 0x4B}

	switch {
	case bytes.HasPrefix(data, gzipMagic):
		os.Stderr.WriteString("DEBUG: Response appears to be gzip compressed, decompressing...\n")
		gunzipped, err := gunzip(data)
		if err != nil {
			return nil, fmt.Errorf("decompress fit file: %w", err)
		}
		os.Stderr.WriteString(fmt.Sprintf("DEBUG: After decompression, length=%d bytes\n", len(gunzipped)))
		return gunzipped, nil
	case bytes.HasPrefix(data, zipMagic):
		os.Stderr.WriteString("DEBUG: Response appears to be a ZIP archive\n")
		fit, err := readFitFromZip(data)
		if err != nil {
			return nil, fmt.Errorf("extract fit from zip: %w", err)
		}
		return fit, nil
	default:
		os.Stderr.WriteString("DEBUG: Response is not gzip or ZIP (likely raw FIT), proceeding with decode...\n")
		return data, nil
	}
}

// decodeRecords decodes the FIT file and returns every record message with a
// usable timestamp.
func decodeRecords(fitBytes []byte) ([]recordSample, error) {
	if len(fitBytes) == 0 {
		os.Stderr.WriteString("DEBUG: No FIT bytes to decode\n")
		return nil, nil
	}

	var records []recordSample
	dec := decoder.New(bytes.NewReader(fitBytes))
	os.Stderr.WriteString("DEBUG: FIT decoder created, starting decode\n")
	for dec.Next() {
		fit, err := dec.Decode()
		if err != nil {
			return nil, fmt.Errorf("decode fit: %w", err)
		}

		for i := range fit.Messages {
			msg := &fit.Messages[i]
			if msg.Num != typedef.MesgNumRecord {
				continue
			}
			if rs, ok := extractRecord(msg); ok {
				records = append(records, rs)
			}
		}
	}
	os.Stderr.WriteString(fmt.Sprintf("DEBUG: Decoding complete, found %d record stream messages (MesgNumRecord=%d)\n", len(records), typedef.MesgNumRecord))
	return records, nil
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
