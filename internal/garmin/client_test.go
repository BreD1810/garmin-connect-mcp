package garmin

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestClientCachesToken verifies that a second call reuses the JWT instead of
// hitting the token endpoint again.
func TestClientCachesToken(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodPost {
			t.Errorf("token method = %s, want POST", r.Method)
		}
		if got, want := r.Header.Get("Authorization"), "ApiKey test-key"; got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		_, _ = io.WriteString(w, "  jwt-token\n")
	}))
	defer srv.Close()

	c := NewClient()
	c.tokenURL = srv.URL
	c.apiKey = "test-key"

	ctx := context.Background()
	for i := 0; i < 2; i++ {
		got, err := c.token(ctx)
		if err != nil {
			t.Fatalf("token call %d: %v", i, err)
		}
		if got != "jwt-token" {
			t.Errorf("token call %d = %q, want %q", i, got, "jwt-token")
		}
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("token endpoint requests = %d, want 1", got)
	}
}

// TestClientFetchActivities verifies the authenticated request shape and JSON
// decoding against a test server.
func TestClientFetchActivities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = io.WriteString(w, "jwt-token")
		case "/activities":
			if got, want := r.Header.Get("Authorization"), "Bearer jwt-token"; got != want {
				t.Errorf("Authorization = %q, want %q", got, want)
			}
			if got := r.URL.Query().Get("limit"); got != "5" {
				t.Errorf("limit = %q, want 5", got)
			}
			if got := r.URL.Query().Get("startDate"); got != "2026-01-01" {
				t.Errorf("startDate = %q, want 2026-01-01", got)
			}
			_, _ = io.WriteString(w, `[{"activityId":42,"activityName":"Morning Run"}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient()
	c.tokenURL = srv.URL + "/token"
	c.activityURL = srv.URL + "/activities"
	c.apiKey = "test-key"

	got, err := c.FetchActivities(context.Background(), 5, "2026-01-01", "")
	if err != nil {
		t.Fatalf("FetchActivities: %v", err)
	}
	if len(got) != 1 || got[0].ActivityID != 42 || got[0].ActivityName != "Morning Run" {
		t.Fatalf("FetchActivities = %+v, want one activity with ID 42", got)
	}
}

// TestClientFetchActivitiesHidesErrorBody ensures an upstream error body stays
// out of the returned error and is only logged at debug level.
func TestClientFetchActivitiesHidesErrorBody(t *testing.T) {
	const secret = "upstream-secret-body"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = io.WriteString(w, "jwt-token")
			return
		}
		http.Error(w, secret, http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewClient()
	c.tokenURL = srv.URL + "/token"
	c.activityURL = srv.URL + "/activities"
	c.apiKey = "test-key"

	_, err := c.FetchActivities(context.Background(), 0, "", "")
	if err == nil {
		t.Fatal("FetchActivities succeeded, want an error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error leaks response body: %v", err)
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error = %v, want it to mention status 500", err)
	}
}

// TestClientDownloadFIT verifies the download path, browser headers, and raw
// payload passthrough.
func TestClientDownloadFIT(t *testing.T) {
	const payload = "raw fit bytes"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/download/42" {
			http.NotFound(w, r)
			return
		}
		if got, want := r.Header.Get("Authorization"), "Bearer jwt-token"; got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		if got := r.Header.Get("User-Agent"); got == "" {
			t.Error("User-Agent is empty")
		}
		_, _ = io.WriteString(w, payload)
	}))
	defer srv.Close()

	c := NewClient()
	c.downloadURL = srv.URL + "/download/%d"
	c.jwt = "jwt-token"
	c.jwtExpiry = time.Now().Add(time.Hour)

	got, err := c.downloadFIT(context.Background(), 42)
	if err != nil {
		t.Fatalf("downloadFIT: %v", err)
	}
	if string(got) != payload {
		t.Errorf("downloadFIT = %q, want %q", got, payload)
	}
}

// TestClientDownloadFITTransportGzip verifies that HTTP-level gzip is decoded
// by the transport, leaving decompressFIT to handle payload-level gzip/ZIP.
func TestClientDownloadFITTransportGzip(t *testing.T) {
	const payload = "raw fit bytes"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_, _ = io.WriteString(gz, payload)
		if err := gz.Close(); err != nil {
			t.Errorf("close gzip writer: %v", err)
		}
	}))
	defer srv.Close()

	c := NewClient()
	c.downloadURL = srv.URL + "/download/%d"
	c.jwt = "jwt-token"
	c.jwtExpiry = time.Now().Add(time.Hour)

	got, err := c.downloadFIT(context.Background(), 42)
	if err != nil {
		t.Fatalf("downloadFIT: %v", err)
	}
	if string(got) != payload {
		t.Errorf("downloadFIT = %q, want %q", got, payload)
	}
}
