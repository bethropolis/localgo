package pull

import (
	"context"
	"encoding/json"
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
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/model"
)

func TestPull_HappyPath(t *testing.T) {
	const content = "pulled content"
	const pin = "1234"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/localsend/v2/register", "/api/localsend/v2/info":
			w.Header().Set("Content-Type", "application/json")
			resp := model.InfoDto{Alias: "Source", Fingerprint: "fp", Download: true, Port: 0}
			_ = jsonEncode(w, resp)
		case "/api/localsend/v2/prepare-download":
			if r.URL.Query().Get("pin") != pin {
				http.Error(w, "pin", http.StatusUnauthorized)
				return
			}
			resp := model.ReceiveRequestResponseDto{
				SessionID: "sess",
				Files: map[string]model.FileDto{
					"f1": {ID: "f1", FileName: "hello.txt", Size: int64(len(content)), FileType: "text/plain"},
				},
			}
			_ = jsonEncode(w, resp)
		case "/api/localsend/v2/download":
			if r.URL.Query().Get("fileId") != "f1" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(content))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	host, portStr, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port, _ := strconv.Atoi(portStr)

	dir := t.TempDir()
	cfg := &config.Config{Alias: "puller", DownloadDir: dir, Port: port}
	err := Pull(context.Background(), cfg, Options{
		From:        net.JoinHostPort(host, portStr),
		Dir:         dir,
		PIN:         pin,
		Port:        port,
		Timeout:     10 * time.Second,
		Concurrency: 1,
	}, logging.NewQuiet())
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "hello.txt"))
	if err != nil {
		t.Fatalf("expected downloaded file: %v", err)
	}
	if string(got) != content {
		t.Errorf("content = %q, want %q", got, content)
	}
	_ = port
}

func jsonEncode(w http.ResponseWriter, v any) error {
	return json.NewEncoder(w).Encode(v)
}

func TestReserveDestination_Traversal(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := reserveDestination(dir, "../../evil.txt", "rename"); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
	dest, reserved, err := reserveDestination(dir, "ok.txt", "rename")
	if err != nil || !reserved {
		t.Fatalf("reserveDestination: %v (reserved=%v)", err, reserved)
	}
	if !strings.HasPrefix(dest, dir) {
		t.Errorf("destination %q escaped %q", dest, dir)
	}
}
