package garmin

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// loadSampleActivities reads the captured API response in testdata/.
func loadSampleActivities(t *testing.T) []Activity {
	t.Helper()
	data, err := os.ReadFile("testdata/list-activities.json")
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	var activities []Activity
	if err := json.Unmarshal(data, &activities); err != nil {
		t.Fatalf("parse sample: %v", err)
	}
	return activities
}

func TestRenderActivitiesTable(t *testing.T) {
	activities := loadSampleActivities(t)
	if len(activities) != 3 {
		t.Fatalf("expected 3 activities, got %d", len(activities))
	}

	table := RenderActivitiesTable(activities)
	lines := strings.Split(strings.TrimRight(table, "\n"), "\n")

	if len(lines) != len(activities)+2 {
		t.Fatalf("expected header + separator + %d rows, got %d lines", len(activities), len(lines))
	}

	wantRows := []string{
		"| 25112214606 | 2026-11-17 18:35 | Mid Sussex - Base | running | 7.97 km | 52:02 | 6:32/km | 152 | 127 m | 3.3 | 0.0 |",
		"| 25107917307 | 2026-11-17 12:28 | Mid Sussex Walking | walking | 1.56 km | 19:58 | 12:46/km | 95 | 19 m | 0.3 | 0.0 |",
		"| 25100478584 | 2026-11-16 17:45 | Mid Sussex - Base | running | 10.01 km | 1:03:39 | 6:22/km | 157 | 134 m | 3.5 | 0.0 |",
	}
	for i, want := range wantRows {
		if lines[i+2] != want {
			t.Errorf("row %d:\n got: %s\nwant: %s", i, lines[i+2], want)
		}
	}
}

func TestFormatPace(t *testing.T) {
	cases := []struct {
		speed float64
		want  string
	}{
		{2.552, "6:32/km"}, // 2.552 m/s
		{0, "n/a"},
		{-1, "n/a"},
	}
	for _, c := range cases {
		if got := formatPace(c.speed); got != c.want {
			t.Errorf("formatPace(%v) = %q, want %q", c.speed, got, c.want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		seconds float64
		want    string
	}{
		{3121.93798828125, "52:02"},
		{3818.56005859375, "1:03:39"},
		{59.6, "1:00"},
	}
	for _, c := range cases {
		if got := formatDuration(c.seconds); got != c.want {
			t.Errorf("formatDuration(%v) = %q, want %q", c.seconds, got, c.want)
		}
	}
}
