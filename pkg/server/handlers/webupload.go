package handlers

import (
	"html/template"
	"net/http"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/httputil"
	"github.com/bethropolis/localgo/pkg/logging"
)

// WebUploadHandler serves the browser dropzone and receives its uploads.
type WebUploadHandler struct {
	config         *config.Config
	receiveHandler *ReceiveHandler
	logger         *logging.Logger
	pinLimiter     *PINLimiter
}

// NewWebUploadHandler creates a WebUploadHandler backed by the receive path.
func NewWebUploadHandler(cfg *config.Config, receive *ReceiveHandler, logger *logging.Logger) *WebUploadHandler {
	return &WebUploadHandler{
		config:         cfg,
		receiveHandler: receive,
		logger:         logger,
		pinLimiter:     NewPINLimiter(),
	}
}

// WebUploadData holds template data for the dropzone page.
type WebUploadData struct {
	Alias           string
	PIN             string
	PinLocked       bool
	PinError        bool
	TooManyAttempts bool
	RetryAfter      string
	MaxFileSize     string
	MaxTotalSize    string
}

// PageHandler renders the dropzone UI at GET /drop.
func (h *WebUploadHandler) PageHandler(w http.ResponseWriter, r *http.Request) {
	pin := r.URL.Query().Get("pin")
	locked, pinError, retry := h.pinStatus(r, pin)
	if retry > 0 {
		setRetryAfter(w, retry)
	}
	alias := h.config.Alias
	if h.config.Private {
		alias = "Anonymous"
	}

	funcMap := template.FuncMap{"formatBytes": cli.FormatBytes}
	tmpl, err := template.New("drop").Funcs(funcMap).Parse(webUploadHTML)
	if err != nil {
		http.Error(w, "Template error", http.StatusInternalServerError)
		return
	}
	data := WebUploadData{
		Alias:           alias,
		PIN:             pin,
		PinLocked:       locked,
		PinError:        pinError,
		TooManyAttempts: retry > 0,
		RetryAfter:      retry.Round(1e9).String(),
	}
	if h.config.MaxFileSize > 0 {
		data.MaxFileSize = cli.FormatBytes(h.config.MaxFileSize)
	}
	if h.config.MaxTotalSize > 0 {
		data.MaxTotalSize = cli.FormatBytes(h.config.MaxTotalSize)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if retry > 0 {
		w.WriteHeader(http.StatusTooManyRequests)
	}
	_ = tmpl.Execute(w, data)
}

func (h *WebUploadHandler) pinStatus(r *http.Request, pin string) (locked, pinError bool, retry durationT) {
	if h.config.PIN == "" {
		return false, false, 0
	}
	ip := httputil.RemoteIP(r).String()
	if ok, wait := h.pinLimiter.Allow(ip); !ok {
		return true, false, wait
	}
	if pin == "" {
		return true, false, 0
	}
	if !pinValid(pin, h.config.PIN) {
		h.pinLimiter.RecordFailure(ip)
		return true, true, 0
	}
	h.pinLimiter.RecordSuccess(ip)
	return false, false, 0
}

// UploadHandler receives multipart file uploads at POST /api/localgo/web-upload.
func (h *WebUploadHandler) UploadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httputil.RespondError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	if !h.authorized(w, r) {
		return
	}
	alias := cli.Sanitize(h.config.Alias)
	result, err := h.receiveHandler.ReceiveWebUploads(w, r, alias, requestIP(r))
	if err != nil {
		h.logger.Warnf("Web upload failed: %v", err)
		httputil.RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.RespondJSON(w, http.StatusOK, map[string]any{"saved": len(result.Saved)})
}

// TextHandler receives pasted text at POST /api/localgo/web-text.
func (h *WebUploadHandler) TextHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httputil.RespondError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	if !h.authorized(w, r) {
		return
	}
	if err := h.receiveHandler.ReceiveWebText(w, r, cli.Sanitize(h.config.Alias), requestIP(r)); err != nil {
		httputil.RespondError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// authorized enforces the PIN and its rate limit.
func (h *WebUploadHandler) authorized(w http.ResponseWriter, r *http.Request) bool {
	if h.config.PIN == "" {
		return true
	}
	ip := httputil.RemoteIP(r).String()
	if ok, retry := h.pinLimiter.Allow(ip); !ok {
		setRetryAfter(w, retry)
		httputil.RespondError(w, http.StatusTooManyRequests, "Too many invalid PIN attempts")
		return false
	}
	pin := r.URL.Query().Get("pin")
	if pin == "" {
		pin = r.Header.Get("X-LocalGo-PIN")
	}
	if !pinValid(pin, h.config.PIN) {
		h.pinLimiter.RecordFailure(ip)
		httputil.RespondError(w, http.StatusUnauthorized, "Invalid PIN")
		return false
	}
	h.pinLimiter.RecordSuccess(ip)
	return true
}

func requestIP(r *http.Request) string {
	if ip := httputil.RemoteIP(r); ip != nil {
		return ip.String()
	}
	return r.RemoteAddr
}
