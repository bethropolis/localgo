package send

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/crypto"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/model"
)

var testLoggerSend = logging.NewQuiet()

func TestSendFiles_HappyPath(t *testing.T) {
	tempDir := t.TempDir()
	filePath := filepath.Join(tempDir, "test.txt")
	fileContent := "hello world"
	if err := os.WriteFile(filePath, []byte(fileContent), 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	sessionID := "test-session-123"
	token := "test-token-456"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/localsend/v2/prepare-upload":
			var req model.PrepareUploadRequestDto
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("failed to decode prepare request: %v", err)
				http.Error(w, "Bad Request", http.StatusBadRequest)
				return
			}

			if len(req.Files) != 1 {
				t.Errorf("expected 1 file, got %d", len(req.Files))
			}

			var fileID string
			for id := range req.Files {
				fileID = id
				break
			}

			resp := model.PrepareUploadResponseDto{
				SessionID: sessionID,
				Files: map[string]string{
					fileID: token,
				},
			}
			json.NewEncoder(w).Encode(resp)

		case "/api/localsend/v2/upload":
			query := r.URL.Query()
			if query.Get("sessionId") != sessionID {
				t.Errorf("wrong session ID: got %s, want %s", query.Get("sessionId"), sessionID)
			}
			if query.Get("token") != token {
				t.Errorf("wrong token: got %s, want %s", query.Get("token"), token)
			}

			body, _ := io.ReadAll(r.Body)
			if string(body) != fileContent {
				t.Errorf("wrong file content: got %s, want %s", string(body), fileContent)
			}

			w.WriteHeader(http.StatusOK)

		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	// Parse the port from httptest URL
	portStr := strings.Split(server.URL, ":")[2]
	port, _ := strconv.Atoi(portStr)

	// Create a dummy config
	cfg := &config.Config{
		Alias: "Sender",
		SecurityContext: &crypto.StoredSecurityContext{
			CertificateHash: "hash",
		},
	}

	ipStr := strings.Split(strings.TrimPrefix(server.URL, "http://"), ":")[0]

	// Create target device based on test server info
	device := &model.Device{
		IP:       ipStr,
		Port:     port,
		Protocol: model.ProtocolTypeHTTP,
		Alias:    "Receiver",
	}

	// Use background context with a timeout just in case
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := SendToDevice(ctx, cfg, device, []string{filePath}, testLoggerSend)
	if err != nil {
		t.Fatalf("SendToDevice failed: %v", err)
	}
}

func TestApplyRemoteNameOverrides(t *testing.T) {
	fileMap := map[string]string{
		"/tmp/localgo-docs-123.zip": "localgo-docs-123.zip",
		"/tmp/report.pdf":           "report.pdf",
	}
	overrides := map[string]string{
		"/tmp/localgo-docs-123.zip": "docs.zip",
		"/tmp/nonexistent.zip":      "ghost.zip",
	}

	applyRemoteNameOverrides(fileMap, overrides)

	if got := fileMap["/tmp/localgo-docs-123.zip"]; got != "docs.zip" {
		t.Errorf("expected override to docs.zip, got %q", got)
	}
	if got := fileMap["/tmp/report.pdf"]; got != "report.pdf" {
		t.Errorf("expected untouched entry to stay report.pdf, got %q", got)
	}
	if _, ok := fileMap["/tmp/nonexistent.zip"]; ok {
		t.Error("expected unknown override path to be ignored, not added")
	}
}

func TestWithRemoteNameOption(t *testing.T) {
	var sc sendConfig
	WithRemoteName("/tmp/a.zip", "b.zip")(&sc)
	WithRemoteName("/tmp/c.zip", "d.zip")(&sc)

	if len(sc.remoteNames) != 2 {
		t.Fatalf("expected 2 overrides, got %d", len(sc.remoteNames))
	}
	if sc.remoteNames["/tmp/a.zip"] != "b.zip" {
		t.Errorf("expected b.zip, got %q", sc.remoteNames["/tmp/a.zip"])
	}
}

func TestUniqueAnonymizedName(t *testing.T) {
	used := make(map[string]int)
	got := []string{
		uniqueAnonymizedName("image.jpg", used),
		uniqueAnonymizedName("image.jpg", used),
		uniqueAnonymizedName("image.jpg", used),
		uniqueAnonymizedName("document.pdf", used),
	}
	want := []string{"image.jpg", "image-1.jpg", "image-2.jpg", "document.pdf"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("name %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestDescribeUploadError(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if got := describeUploadError(cancelled, context.Canceled).Error(); !strings.Contains(got, "cancelled") {
		t.Errorf("cancelled context reported as %q", got)
	}
	if got := describeUploadError(context.Background(), context.Canceled).Error(); !strings.Contains(got, "stalled") {
		t.Errorf("idle timeout reported as %q", got)
	}
}

func TestUploadStream_EscapesPIN(t *testing.T) {
	var gotPIN string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPIN = r.URL.Query().Get("pin")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	host, portStr, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	device := &model.Device{IP: host, Port: port}

	const pin = "a&b= c"
	err = uploadStream(context.Background(), srv.Client(), device,
		&memReadSeekCloser{bytes.NewReader([]byte("x"))}, 1,
		"file", "session", "token", "http", pin, nil, testLoggerSend, uploadOptions{})
	if err != nil {
		t.Fatalf("uploadStream: %v", err)
	}
	if gotPIN != pin {
		t.Errorf("pin = %q, want %q", gotPIN, pin)
	}
}
