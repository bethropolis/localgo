package handlers

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/server/services"
)

func TestDownloadHandler_MaxDownloads(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{DownloadDir: dir, HttpsEnabled: false}
	sendSvc := services.NewSendService()
	session, err := sendSvc.CreateSession(
		map[string]model.FileDto{"f1": {ID: "f1", FileName: "a.txt", Size: 5, FileType: "text/plain"}},
		map[string]string{"f1": filePath},
	)
	if err != nil {
		t.Fatal(err)
	}

	h := NewDownloadHandler(cfg, sendSvc, testLogger)
	var shutdowns atomic.Int32
	h.SetShutdownFn(func() { shutdowns.Add(1) })
	h.SetBounds(2, 0)

	download := func() {
		req := httptest.NewRequest(http.MethodGet, "/api/localsend/v2/download?sessionId="+session.SessionID+"&fileId=f1", nil)
		rr := httptest.NewRecorder()
		h.DownloadHandler(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
	}

	download()
	time.Sleep(700 * time.Millisecond)
	if shutdowns.Load() != 0 {
		t.Fatal("shutdown triggered before the limit")
	}
	download()
	deadline := time.Now().Add(2 * time.Second)
	for shutdowns.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if shutdowns.Load() == 0 {
		t.Error("expected shutdown after reaching max downloads")
	}
}
