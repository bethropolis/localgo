package handlers

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"strings"

	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/httputil"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/server/services"
)

// V3Handler handles the protocol v3 discovery endpoints (/nonce, /register).
//
// Upstream status (localsend/localsend main): the nonce exchange and the
// register response shape are implemented, but register does not yet verify
// the sender token — the server stub is marked "TODO: not wired up yet" and
// simply returns its own info. These handlers intentionally mirror that
// behavior so a v3 client interoperates; token verification belongs here
// once upstream wires it up.
type V3Handler struct {
	config          *config.Config
	registryService *services.RegistryService
	sendService     *services.SendService
	nonceService    *services.NonceService
	logger          *logging.Logger
}

// NewV3Handler creates a new V3Handler.
func NewV3Handler(cfg *config.Config, registryService *services.RegistryService, sendService *services.SendService, nonceService *services.NonceService, logger *logging.Logger) *V3Handler {
	return &V3Handler{
		config:          cfg,
		registryService: registryService,
		sendService:     sendService,
		nonceService:    nonceService,
		logger:          logger,
	}
}

// peerIdentifier identifies a v3 peer the way upstream does: the public key
// from its TLS client certificate (SPKI PEM) when one was presented,
// otherwise its IP address.
func peerIdentifier(r *http.Request) string {
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		if der, err := x509.MarshalPKIXPublicKey(r.TLS.PeerCertificates[0].PublicKey); err == nil {
			return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
		}
	}
	return httputil.RemoteIP(r).String()
}

// NonceHandler handles POST /api/localsend/v3/nonce.
func (h *V3Handler) NonceHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httputil.RespondError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	// Same 64 KiB cap as upstream's SMALL_JSON_BODY_LIMIT / our v2 /register.
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)

	var requestDto model.NonceRequestDto
	if err := json.NewDecoder(r.Body).Decode(&requestDto); err != nil {
		h.logger.Infof("Error decoding /v3/nonce request from %s: %v", r.RemoteAddr, err)
		httputil.RespondError(w, http.StatusBadRequest, "Request body malformed")
		return
	}
	defer r.Body.Close()

	remoteNonce, err := services.DecodeNonce(requestDto.Nonce)
	if err != nil {
		h.logger.Warnf("Failed to decode nonce from base64 (client %s)", r.RemoteAddr)
		httputil.RespondError(w, http.StatusBadRequest, "Invalid nonce format")
		return
	}
	if !services.ValidateNonce(remoteNonce) {
		h.logger.Warnf("Invalid nonce received from %s", r.RemoteAddr)
		httputil.RespondError(w, http.StatusBadRequest, "Invalid nonce")
		return
	}

	identifier := peerIdentifier(r)
	generated := h.nonceService.Exchange(identifier, remoteNonce)

	h.logger.Infof("Nonce exchange successful for client: %s", r.RemoteAddr)
	httputil.RespondJSON(w, http.StatusOK, model.NonceResponseDto{
		Nonce: services.EncodeNonce(generated),
	})
}

// RegisterHandler handles POST /api/localsend/v3/register.
//
// Like the upstream stub, it registers the peer for discovery and returns
// our own info with the fingerprint in the v3 "token" field. It does not
// verify the sender's token yet (see type comment).
func (h *V3Handler) RegisterHandler(w http.ResponseWriter, r *http.Request) {
	if h.config.SecurityContext == nil {
		h.logger.Info("Error: Security context not available for /v3/register")
		httputil.RespondError(w, http.StatusInternalServerError, "Internal Server Error: Security context missing")
		return
	}

	if r.Method != http.MethodPost {
		httputil.RespondError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)

	var requestDto model.RegisterRequestDtoV3
	if err := json.NewDecoder(r.Body).Decode(&requestDto); err != nil {
		h.logger.Infof("Error decoding /v3/register request from %s: %v", r.RemoteAddr, err)
		httputil.RespondError(w, http.StatusBadRequest, "Request body malformed")
		return
	}
	defer r.Body.Close()

	if requestDto.Token != "" && requestDto.Token == h.config.GetFingerprint() {
		h.logger.Info("Received /v3/register request from self, ignoring.")
		httputil.RespondError(w, http.StatusPreconditionFailed, "Self-discovered")
		return
	}

	// Convert to the v2-shaped device record: v3 enum values arrive
	// uppercase ("DESKTOP", "HTTPS"), our registry uses lowercase.
	deviceType := model.DeviceType(strings.ToLower(string(requestDto.DeviceType)))
	isHTTPS := strings.EqualFold(string(requestDto.Protocol), string(model.ProtocolTypeHTTPS))
	device := model.NewDevice(model.RegisterDto{
		Alias:       requestDto.Alias,
		Version:     requestDto.Version,
		DeviceModel: requestDto.DeviceModel,
		DeviceType:  deviceType,
		Fingerprint: requestDto.Token,
		Port:        requestDto.Port,
		Protocol:    model.ProtocolType(strings.ToLower(string(requestDto.Protocol))),
		Download:    requestDto.HasWebInterface,
	}, httputil.RemoteIP(r), requestDto.Port, isHTTPS)
	h.registryService.RegisterDevice(device)

	h.logger.Infof("Received /v3/register request from %s: Alias=%s", r.RemoteAddr, requestDto.Alias)

	downloadCapable := h.sendService.GetSession() != nil

	respAlias := h.config.Alias
	respDeviceModel := h.config.DeviceModel
	respDeviceType := h.config.DeviceType
	if h.config.Private {
		respAlias = "Anonymous"
		respDeviceModel = nil
		respDeviceType = model.DeviceTypeHeadless
	}

	httputil.RespondJSON(w, http.StatusOK, model.RegisterResponseDtoV3{
		Alias:           respAlias,
		Version:         config.ProtocolVersion,
		DeviceModel:     respDeviceModel,
		DeviceType:      model.DeviceType(strings.ToUpper(string(respDeviceType))),
		Token:           h.config.GetFingerprint(),
		HasWebInterface: downloadCapable,
	})
}
