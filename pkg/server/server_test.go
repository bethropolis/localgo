package server

import (
	"context"
	"io"
	"net"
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
	handler := securityMiddleware(next, nil)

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

func TestParseAllowedSubnets(t *testing.T) {
	nets, err := parseAllowedSubnets([]string{"192.168.1.0/24", " 2001:db8::/32 ", ""})
	if err != nil {
		t.Fatalf("parseAllowedSubnets: %v", err)
	}
	if len(nets) != 2 {
		t.Fatalf("got %d networks, want 2", len(nets))
	}
	if _, err := parseAllowedSubnets([]string{"not-a-cidr"}); err == nil {
		t.Fatal("expected an error for an invalid CIDR")
	}
}

func TestIPAllowed(t *testing.T) {
	nets, err := parseAllowedSubnets([]string{"192.168.1.0/24", "2001:db8::/32"})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		ip   string
		want bool
	}{
		{"192.168.1.10", true},
		{"10.0.0.1", false},
		{"127.0.0.1", true},
		{"::1", true},
		{"2001:db8::5", true},
		{"2001:db9::5", false},
	}
	for _, tt := range tests {
		if got := ipAllowed(net.ParseIP(tt.ip), nets); got != tt.want {
			t.Errorf("ipAllowed(%s) = %v, want %v", tt.ip, got, tt.want)
		}
	}
	if !ipAllowed(nil, nets) {
		t.Error("nil IP should not be rejected by the allowlist")
	}
}

func TestSecurityMiddleware_SubnetAllowlist(t *testing.T) {
	allowed, err := parseAllowedSubnets([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	handler := securityMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), allowed)

	tests := []struct {
		remote string
		want   int
	}{
		{"192.168.1.5:1234", http.StatusForbidden},
		{"10.1.2.3:1234", http.StatusOK},
		{"127.0.0.1:1234", http.StatusOK},
	}
	for _, tt := range tests {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = tt.remote
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tt.want {
			t.Errorf("remote %s: got %d, want %d", tt.remote, w.Code, tt.want)
		}
	}
}
