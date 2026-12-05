package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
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
