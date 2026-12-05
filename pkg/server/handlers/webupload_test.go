package handlers

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/server/services"
)

func newWebHandler(t *testing.T, cfg *config.Config) (*WebUploadHandler, string) {
	t.Helper()
	dir := t.TempDir()
	cfg.DownloadDir = dir
	recv := NewReceiveHandler(cfg, services.NewReceiveService(), nil, context.Background(), testLogger)
	return NewWebUploadHandler(cfg, recv, testLogger), dir
}

func multipartBody(t *testing.T, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	mw.Close()
	return body, mw.FormDataContentType()
}

func postUpload(h *WebUploadHandler, body *bytes.Buffer, contentType, query string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/localgo/web-upload"+query, bytes.NewReader(body.Bytes()))
	req.Header.Set("Content-Type", contentType)
	req.RemoteAddr = "192.168.1.9:5555"
	rr := httptest.NewRecorder()
	h.UploadHandler(rr, req)
	return rr
}

func TestWebUpload_StreamsToDisk(t *testing.T) {
	h, dir := newWebHandler(t, &config.Config{AutoAccept: true})
	content := []byte(strings.Repeat("data", 1000))
	body, ct := multipartBody(t, "report.bin", content)

	if rr := postUpload(h, body, ct, ""); rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rr.Code, rr.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(dir, "report.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, content) {
		t.Errorf("content mismatch: %d bytes", len(got))
	}
}

func TestWebUpload_PathTraversalRejected(t *testing.T) {
	h, dir := newWebHandler(t, &config.Config{AutoAccept: true})
	body, ct := multipartBody(t, "../../evil.txt", []byte("x"))

	postUpload(h, body, ct, "")

	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.txt")); err == nil {
		t.Fatal("file escaped the download directory")
	}
}

func TestWebUpload_PINRequired(t *testing.T) {
	h, _ := newWebHandler(t, &config.Config{AutoAccept: true, PIN: "2468"})
	body, ct := multipartBody(t, "a.txt", []byte("x"))

	if rr := postUpload(h, body, ct, ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rr.Code)
	}

	body, ct = multipartBody(t, "a.txt", []byte("x"))
	if rr := postUpload(h, body, ct, "?pin=2468"); rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
}

func TestWebUpload_PINLockout(t *testing.T) {
	h, _ := newWebHandler(t, &config.Config{AutoAccept: true, PIN: "2468"})
	for i := 0; i < 5; i++ {
		body, ct := multipartBody(t, "a.txt", []byte("x"))
		postUpload(h, body, ct, "?pin=wrong")
	}
	body, ct := multipartBody(t, "a.txt", []byte("x"))
	rr := postUpload(h, body, ct, "?pin=wrong")
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rr.Code)
	}
}

func TestWebUpload_SizeQuota(t *testing.T) {
	h, _ := newWebHandler(t, &config.Config{AutoAccept: true, MaxFileSize: 10})
	body, ct := multipartBody(t, "big.bin", bytes.Repeat([]byte("x"), 100))

	if rr := postUpload(h, body, ct, ""); rr.Code == http.StatusOK {
		t.Fatal("expected the oversized upload to be rejected")
	}
}
