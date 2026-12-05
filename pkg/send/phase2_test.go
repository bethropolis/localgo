package send

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/model"
)

// newTransferServer emulates the receiver's prepare/upload endpoints.
func newTransferServer(t *testing.T, uploadStatus func(n int) int, captured *model.PrepareUploadRequestDto) (*httptest.Server, *model.Device, *atomic.Int32) {
	t.Helper()
	var uploads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/localsend/v2/prepare-upload":
			var req model.PrepareUploadRequestDto
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode prepare: %v", err)
				http.Error(w, "bad", http.StatusBadRequest)
				return
			}
			if captured != nil {
				*captured = req
			}
			resp := model.PrepareUploadResponseDto{SessionID: "session", Files: map[string]string{}}
			for id := range req.Files {
				resp.Files[id] = "token"
			}
			json.NewEncoder(w).Encode(resp)
		case "/api/localsend/v2/upload":
			w.WriteHeader(uploadStatus(int(uploads.Add(1))))
		default:
			http.NotFound(w, r)
		}
	}))
	host, portStr, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	return srv, &model.Device{IP: host, Port: port, Protocol: model.ProtocolTypeHTTP, Alias: "recv"}, &uploads
}

func tempFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSendToDevice_VerifySendsSHA256(t *testing.T) {
	const content = "verify me"
	path := tempFile(t, content)

	var captured model.PrepareUploadRequestDto
	srv, dev, _ := newTransferServer(t, func(int) int { return http.StatusOK }, &captured)
	defer srv.Close()

	if err := SendToDevice(context.Background(), &config.Config{Alias: "sender"}, dev, []string{path}, testLoggerSend, WithVerify(true)); err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256([]byte(content))
	want := hex.EncodeToString(sum[:])
	for _, f := range captured.Files {
		if f.SHA256 == nil || *f.SHA256 != want {
			t.Errorf("SHA256 = %v, want %s", f.SHA256, want)
		}
	}
}

func TestSendToDevice_RetriesTransientFailure(t *testing.T) {
	path := tempFile(t, "retry")
	srv, dev, uploads := newTransferServer(t, func(n int) int {
		if n < 2 {
			return http.StatusInternalServerError
		}
		return http.StatusOK
	}, nil)
	defer srv.Close()

	if err := SendToDevice(context.Background(), &config.Config{Alias: "sender"}, dev, []string{path}, testLoggerSend, WithRetries(1)); err != nil {
		t.Fatalf("expected retry to succeed: %v", err)
	}
	if got := uploads.Load(); got != 2 {
		t.Errorf("uploads = %d, want 2", got)
	}
}

func TestSendToDevice_DoesNotRetry4xx(t *testing.T) {
	path := tempFile(t, "no retry")
	srv, dev, uploads := newTransferServer(t, func(int) int { return http.StatusForbidden }, nil)
	defer srv.Close()

	err := SendToDevice(context.Background(), &config.Config{Alias: "sender"}, dev, []string{path}, testLoggerSend, WithRetries(2))
	if err == nil {
		t.Fatal("expected an error for HTTP 403")
	}
	if got := uploads.Load(); got != 1 {
		t.Errorf("uploads = %d, want 1 (403 must not be retried)", got)
	}
}
