package garmin

import (
	"reflect"
	"testing"
)

// TestActivityQueryParams verifies which query parameters the fetch sends.
// Critically, an omitted limit must not produce a limit parameter, so
// Garmin's API default of 99 applies. Makes no network calls.
func TestActivityQueryParams(t *testing.T) {
	cases := []struct {
		name       string
		count      int
		start, end string
		want       map[string]string
	}{
		{"all omitted", 0, "", "", map[string]string{}},
		{"negative count treated as omitted", -1, "", "", map[string]string{}},
		{"limit only", 5, "", "", map[string]string{"limit": "5"}},
		{"dates only", 0, "2026-01-01", "2026-01-31", map[string]string{
			"startDate": "2026-01-01", "endDate": "2026-01-31",
		}},
		{"start only", 0, "2026-01-01", "", map[string]string{"startDate": "2026-01-01"}},
		{"end only", 0, "", "2026-01-31", map[string]string{"endDate": "2026-01-31"}},
		{"everything", 100, "2026-01-01", "2026-01-31", map[string]string{
			"limit": "100", "startDate": "2026-01-01", "endDate": "2026-01-31",
		}},
	}
	for _, c := range cases {
		got := activityQueryParams(c.count, c.start, c.end)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: activityQueryParams(%d, %q, %q) = %v, want %v",
				c.name, c.count, c.start, c.end, got, c.want)
		}
	}
}
