package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/history"
	"github.com/bethropolis/localgo/pkg/logging"
)

func TestSecurityMiddleware_Origin(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := securityMiddleware(next)

	const requestHost = "192.168.1.5:53317"

	tests := []struct {
		name   string
		origin string
		want   int
	}{
		{"no origin", "", http.StatusOK},
		{"same host", "http://192.168.1.5:53317", http.StatusOK},
		{"same host https", "https://192.168.1.5:53317", http.StatusOK},
		{"localhost any port", "http://localhost:3000", http.StatusOK},
		{"loopback v4", "http://127.0.0.1", http.StatusOK},
		{"loopback v6", "http://[::1]:8080", http.StatusOK},
		{"localhost suffix attack", "http://localhost.evil.com", http.StatusForbidden},
		{"loopback suffix attack", "http://127.0.0.1.evil.com", http.StatusForbidden},
		{"loopback v6 suffix attack", "http://[::1].evil.com", http.StatusForbidden},
		{"host suffix attack", "http://192.168.1.5.evil.com", http.StatusForbidden},
		{"unrelated origin", "https://evil.com", http.StatusForbidden},
		{"non-http scheme", "file://localhost", http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://"+requestHost+"/", nil)
			req.Host = requestHost
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Errorf("origin %q: got %d, want %d", tt.origin, w.Code, tt.want)
			}
		})
	}
}

func TestServer_RequestShutdownStopsStart(t *testing.T) {
	cfg := &config.Config{
		Port:         0,
		HttpsEnabled: false,
		DownloadDir:  t.TempDir(),
		HistoryFile:  history.DisabledSentinel,
		Alias:        "test",
	}
	srv := NewServer(cfg, logging.NewQuiet())

	ready := make(chan struct{}, 1)
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Start(context.Background(), ready) }()

	select {
	case <-ready:
	case err := <-errCh:
		t.Fatalf("server failed before becoming ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not become ready")
	}

	srv.RequestShutdown()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Start returned error after shutdown request: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Start did not return after RequestShutdown")
	}
}

func TestWithBodyLimit(t *testing.T) {
	h := withBodyLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	}), 10)

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("a", 100)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want %d", w.Code, http.StatusRequestEntityTooLarge)
	}
}
