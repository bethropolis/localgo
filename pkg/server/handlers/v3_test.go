package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/crypto"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/server/services"
)

func newV3TestHandler() (*V3Handler, *services.NonceService, *config.Config) {
	secCtx := &crypto.StoredSecurityContext{
		CertificateHash: "testfingerprint123",
	}
	cfg := &config.Config{
		Alias:           "TestDevice",
		HttpsEnabled:    true,
		DeviceType:      model.DeviceTypeDesktop,
		SecurityContext: secCtx,
	}
	nonceSvc := services.NewNonceService()
	handler := NewV3Handler(cfg, services.NewRegistryService(), services.NewSendService(), nonceSvc, testLogger)
	return handler, nonceSvc, cfg
}

func TestV3Handler_NonceHandler(t *testing.T) {
	handler, nonceSvc, _ := newV3TestHandler()

	sent := services.GenerateNonce()
	body, _ := json.Marshal(model.NonceRequestDto{Nonce: services.EncodeNonce(sent)})

	req := httptest.NewRequest(http.MethodPost, "/api/localsend/v3/nonce", bytes.NewReader(body))
	w := httptest.NewRecorder()
	handler.NonceHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", w.Code, w.Body.String())
	}

	var resp model.NonceResponseDto
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	returned, err := services.DecodeNonce(resp.Nonce)
	if err != nil {
		t.Fatalf("response nonce is not base64url: %v", err)
	}
	if len(returned) != services.NonceLength {
		t.Errorf("returned nonce length = %d, want %d", len(returned), services.NonceLength)
	}
	if bytes.Equal(returned, sent) {
		t.Error("returned nonce must differ from the sent nonce")
	}

	// httptest requests come from 192.0.2.1; identity falls back to IP
	// because no TLS client certificate is present.
	stored, ok := nonceSvc.Received("192.0.2.1")
	if !ok || !bytes.Equal(stored, sent) {
		t.Errorf("server did not store the sent nonce for 192.0.2.1 (%v, %v)", stored, ok)
	}
}

func TestV3Handler_NonceHandler_RejectsBadInput(t *testing.T) {
	handler, _, _ := newV3TestHandler()

	cases := map[string]string{
		"not base64url": "!!!nope!!!",
		"too short":     services.EncodeNonce([]byte{1, 2, 3}),
	}
	for name, nonce := range cases {
		body, _ := json.Marshal(model.NonceRequestDto{Nonce: nonce})
		req := httptest.NewRequest(http.MethodPost, "/api/localsend/v3/nonce", bytes.NewReader(body))
		w := httptest.NewRecorder()
		handler.NonceHandler(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", name, w.Code)
		}
	}
}

func TestV3Handler_RegisterHandler(t *testing.T) {
	handler, _, cfg := newV3TestHandler()

	body, _ := json.Marshal(model.RegisterRequestDtoV3{
		Alias:    "Phone",
		Version:  "3.0",
		Token:    "peer-token-abc",
		Port:     53317,
		Protocol: model.ProtocolTypeHTTPS,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/localsend/v3/register", bytes.NewReader(body))
	w := httptest.NewRecorder()
	handler.RegisterHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", w.Code, w.Body.String())
	}

	var resp model.RegisterResponseDtoV3
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Token != cfg.GetFingerprint() {
		t.Errorf("token = %q, want own fingerprint %q", resp.Token, cfg.GetFingerprint())
	}
	if resp.Alias != "TestDevice" {
		t.Errorf("alias = %q, want TestDevice", resp.Alias)
	}
	// Upstream serde emits screaming-snake enum values on the v3 wire.
	if !strings.Contains(w.Body.String(), `"deviceType":"DESKTOP"`) {
		t.Errorf("deviceType must be uppercase on the v3 wire, body: %s", w.Body.String())
	}
}

func TestV3Handler_RegisterHandler_SelfDiscovered(t *testing.T) {
	handler, _, cfg := newV3TestHandler()

	body, _ := json.Marshal(model.RegisterRequestDtoV3{
		Alias:    "TestDevice",
		Version:  "3.0",
		Token:    cfg.GetFingerprint(),
		Port:     53317,
		Protocol: model.ProtocolTypeHTTPS,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/localsend/v3/register", bytes.NewReader(body))
	w := httptest.NewRecorder()
	handler.RegisterHandler(w, req)

	if w.Code != http.StatusPreconditionFailed {
		t.Errorf("expected 412 for self-registration, got %d", w.Code)
	}
}
