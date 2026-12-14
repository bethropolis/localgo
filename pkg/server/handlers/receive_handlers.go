package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/clipboard"
	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/history"
	"github.com/bethropolis/localgo/pkg/httputil"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/server/services"
	"github.com/bethropolis/localgo/pkg/storage"
)

// maxTextSize is the maximum bytes read from a text/plain body before
// falling back to saving as a file (prevents memory exhaustion).
const maxTextSize = 1 * 1024 * 1024 // 1 MB

// ReceiveHandler handles file receiving requests (/prepare-upload, /upload, /cancel).
type ReceiveHandler struct {
	config         *config.Config
	receiveService *services.ReceiveService
	logger         *logging.Logger
	historyLog     *history.Logger
	promptMutex    sync.Mutex
	shutdownCtx    context.Context
	pinLimiter     *PINLimiter
	// pending, when non-nil, routes accept/reject decisions to an external
	// controller (see EnableTransferHook, pkg/ipc) instead of the
	// interactive terminal prompt.
	pending *PendingRegistry
	// broker, when non-nil, streams transfer activity to IPC/SSE consumers.
	broker PublishBroker
	// lastProgress throttles progress event publishing per file.
	progressMu   sync.Mutex
	lastProgress map[string]int64
}

// SetEventBroker enables streaming of transfer activity to IPC/SSE consumers.
func (h *ReceiveHandler) SetEventBroker(broker PublishBroker) {
	h.broker = broker
	h.lastProgress = make(map[string]int64)
}

// NewReceiveHandler creates a new ReceiveHandler.
func NewReceiveHandler(cfg *config.Config, receiveService *services.ReceiveService, historyLog *history.Logger, shutdownCtx context.Context, logger *logging.Logger) *ReceiveHandler {
	return &ReceiveHandler{
		config:         cfg,
		receiveService: receiveService,
		logger:         logger,
		historyLog:     historyLog,
		shutdownCtx:    shutdownCtx,
		pinLimiter:     NewPINLimiter(),
	}
}

// EnableTransferHook routes transfer accept/reject decisions to an external
// controller instead of the interactive terminal prompt. It returns the
// registry the controller decides on (see pkg/ipc).
func (h *ReceiveHandler) EnableTransferHook() *PendingRegistry {
	if h.pending == nil {
		h.pending = NewPendingRegistry(h.broker)
	}
	return h.pending
}

// PrepareUploadHandlerV2 handles POST /v2/prepare-upload requests.
func (h *ReceiveHandler) PrepareUploadHandlerV2(w http.ResponseWriter, r *http.Request) {
	h.logger.Info("Received /prepare-upload request")
	if r.Method != http.MethodPost {
		httputil.RespondError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	// --- PIN Check ---
	if !checkPIN(w, r, h.pinLimiter, h.config.PIN) {
		return
	}

	// --- Decode Request ---
	// Limit request body to prevent memory exhaustion from massive JSON (1 MB limit)
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024*1024))
	var requestDto model.PrepareUploadRequestDto
	err := decoder.Decode(&requestDto)
	if err != nil {
		h.logger.Errorf("Error decoding /prepare-upload request from %s: %v", r.RemoteAddr, err)
		httputil.RespondError(w, http.StatusBadRequest, "Request body malformed")
		return
	}
	defer r.Body.Close()

	// Sanitize filenames: strip control characters to prevent UI spoofing
	// and terminal escape injection on display.
	for id, f := range requestDto.Files {
		f.FileName = sanitizeName(f.FileName)
		if f.FileName == "" {
			h.logger.Warnf("Rejected transfer from %s: file '%s' has empty name after sanitization", cli.Sanitize(requestDto.Info.Alias), id)
			httputil.RespondError(w, http.StatusBadRequest, "Invalid filename")
			return
		}
		requestDto.Files[id] = f
	}

	if len(requestDto.Files) == 0 {
		h.logger.Info("Received empty file list on prepare-upload, returning 204 Finished")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Extract IP from RemoteAddr early
	senderIP, _, _ := net.SplitHostPort(r.RemoteAddr)

	sender := model.DeviceInfo{
		Alias:       cli.Sanitize(requestDto.Info.Alias),
		Version:     requestDto.Info.Version,
		DeviceModel: requestDto.Info.DeviceModel,
		DeviceType:  requestDto.Info.DeviceType,
		Fingerprint: requestDto.Info.EffectiveFingerprint(),
		IP:          senderIP,
	}

	// --- Clipboard Message Detection ---
	// The official LocalSend embeds clipboard text in the Preview field.
	// Only short-circuit when it's a single clipboard message (full content
	// already present, Size matches Preview length). Fall through to the
	// normal upload path otherwise.
	var clipboardMessage string
	var clipboardFileID string
	for id, f := range requestDto.Files {
		if f.Preview != nil && *f.Preview != "" && strings.HasPrefix(f.FileType, "text/plain") {
			if len(requestDto.Files) == 1 && f.Size == int64(len(*f.Preview)) {
				clipboardMessage = *f.Preview
				clipboardFileID = id
			}
			break
		}
	}

	if clipboardMessage != "" {
		h.logger.Infof("Clipboard message from %s", cli.Sanitize(requestDto.Info.Alias))
		if !h.config.AutoAccept {
			isTrusted := false
			if sender.Fingerprint != "" && len(h.config.TrustedFingerprints) > 0 {
				for _, trusted := range h.config.TrustedFingerprints {
					if strings.EqualFold(trusted, sender.Fingerprint) {
						isTrusted = true
						break
					}
				}
			}
			if !isTrusted {
				if h.pending != nil {
					accepted := h.awaitIPCDecision(PendingTransfer{
						SenderAlias: cli.Sanitize(requestDto.Info.Alias),
						SenderIP:    senderIP,
						Clipboard:   true,
						Files: []PendingFile{{
							ID:   clipboardFileID,
							Name: "clipboard message",
							Size: int64(len(clipboardMessage)),
							Type: "text/plain",
						}},
					}, promptTimeout)
					if !accepted {
						httputil.RespondError(w, http.StatusForbidden, "Rejected")
						return
					}
				} else {
					// Never queue behind an active prompt: the sender would hang
					// with no feedback. Fail fast so it can retry or surface it.
					if !h.promptMutex.TryLock() {
						httputil.RespondError(w, http.StatusConflict, "Another transfer is awaiting approval")
						return
					}
					accepted := h.promptForClipboard(cli.Sanitize(requestDto.Info.Alias), r.RemoteAddr, clipboardMessage)
					h.promptMutex.Unlock()
					if !accepted {
						httputil.RespondError(w, http.StatusForbidden, "Rejected")
						return
					}
				}
			}
		}

		sanitizedAlias := cli.Sanitize(requestDto.Info.Alias)

		if !h.config.NoClipboard {
			if err := clipboard.Write(clipboardMessage); err != nil {
				h.logger.Warnf("Clipboard write failed (%v), saving text as file instead", err)
			} else {
				h.logger.Infof("Clipboard message from %s accepted and copied", sanitizedAlias)
				fmt.Fprintln(os.Stderr, "✓ Copied to clipboard!")
				os.Stderr.Sync()
				h.logTransfer(sanitizedAlias, senderIP, "<clipboard>", "<clipboard>", int64(len(clipboardMessage)), "text/plain", history.StatusClipboard)
				h.runExecHook("<clipboard>", "<clipboard>", sanitizedAlias, senderIP, int64(len(clipboardMessage)))
				h.publishComplete("<clipboard>", sanitizedAlias, senderIP, "<clipboard>", int64(len(clipboardMessage)), "text/plain")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}

		// Fallback: save as file
		clipboardFilePath := storage.ResolveDuplicateFilename(h.config.DownloadDir, "clipboard.txt")
		if err := os.WriteFile(clipboardFilePath, []byte(clipboardMessage), 0600); err != nil {
			h.logger.Errorf("Failed to save clipboard text to %s: %v", clipboardFilePath, err)
			httputil.RespondError(w, http.StatusInternalServerError, "Failed to save clipboard")
			return
		}
		h.logger.Infof("Clipboard message from %s saved to %s", sanitizedAlias, clipboardFilePath)
		fmt.Fprintln(os.Stderr, "✓ Saved clipboard to file")
		os.Stderr.Sync()
		h.logTransfer(sanitizedAlias, senderIP, "clipboard.txt", clipboardFilePath, int64(len(clipboardMessage)), "text/plain", history.StatusClipboard)
		h.runExecHook(clipboardFilePath, "clipboard.txt", sanitizedAlias, senderIP, int64(len(clipboardMessage)))
		h.publishComplete("clipboard.txt", sanitizedAlias, senderIP, clipboardFilePath, int64(len(clipboardMessage)), "text/plain")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// --- Check Disk Space ---
	var totalSize int64
	for _, f := range requestDto.Files {
		if f.Size < 0 {
			h.logger.Warnf("Rejected transfer from %s: file '%s' has negative size (%d)", cli.Sanitize(requestDto.Info.Alias), cli.Sanitize(f.FileName), f.Size)
			httputil.RespondError(w, http.StatusBadRequest, "Invalid file size")
			return
		}
		totalSize += f.Size
	}

	// --- Size Quotas ---
	if h.config.MaxFileSize > 0 {
		for _, f := range requestDto.Files {
			if f.Size > h.config.MaxFileSize {
				h.logger.Warnf("Rejected transfer from %s: file '%s' (%s) exceeds max_file_size (%s)",
					cli.Sanitize(requestDto.Info.Alias), cli.Sanitize(f.FileName), cli.FormatBytes(f.Size), cli.FormatBytes(h.config.MaxFileSize))
				httputil.RespondError(w, http.StatusRequestEntityTooLarge, "File exceeds the receiver's size limit")
				return
			}
		}
	}
	if h.config.MaxTotalSize > 0 && totalSize > h.config.MaxTotalSize {
		h.logger.Warnf("Rejected transfer from %s: total %s exceeds max_total_size (%s)",
			cli.Sanitize(requestDto.Info.Alias), cli.FormatBytes(totalSize), cli.FormatBytes(h.config.MaxTotalSize))
		httputil.RespondError(w, http.StatusRequestEntityTooLarge, "Transfer exceeds the receiver's total size limit")
		return
	}

	freeSpace, fsErr := storage.CheckFreeSpace(h.config.DownloadDir)
	if fsErr == nil {
		const safetyBuffer = 50 * 1024 * 1024
		if freeSpace < uint64(totalSize)+safetyBuffer {
			h.logger.Warnf("Rejected transfer from %s: Insufficient disk space (Required: %s, Available: %s)",
				cli.Sanitize(requestDto.Info.Alias), cli.FormatBytes(totalSize), cli.FormatBytes(int64(freeSpace)))
			httputil.RespondError(w, http.StatusBadRequest, "Insufficient storage space on receiver")
			return
		}
	}

	h.logger.Infof("PrepareUpload request from %s (%s) for %d files:", cli.Sanitize(requestDto.Info.Alias), r.RemoteAddr, len(requestDto.Files))

	// --- Interactive Accept/Reject Prompt ---
	if !h.config.AutoAccept {
		// Check if sender fingerprint is in trusted_fingerprints whitelist
		isTrusted := false
		if sender.Fingerprint != "" && len(h.config.TrustedFingerprints) > 0 {
			for _, trusted := range h.config.TrustedFingerprints {
				if strings.EqualFold(trusted, sender.Fingerprint) {
					isTrusted = true
					break
				}
			}
		}

		if !isTrusted {
			var accepted bool
			if h.pending != nil {
				accepted = h.awaitIPCDecision(PendingTransfer{
					SenderAlias: sender.Alias,
					SenderIP:    sender.IP,
					Files:       pendingFilesFromDTO(requestDto.Files),
				}, promptTimeout)
			} else {
				// Never queue behind an active prompt: the sender would hang
				// with no feedback. Fail fast so it can retry or surface it.
				if !h.promptMutex.TryLock() {
					httputil.RespondError(w, http.StatusConflict, "Another transfer is awaiting approval")
					return
				}
				accepted = h.promptUserForAcceptance(sender, requestDto.Files)
				h.promptMutex.Unlock()
			}
			if !accepted {
				h.logger.Infof("Transfer rejected by user")
				httputil.RespondError(w, http.StatusForbidden, "Rejected") // 403 Forbidden
				return
			}
		}
	}

	// --- Simulate Acceptance & Create Session ---
	session, err := h.receiveService.CreateSession(sender, requestDto.Files)
	if err != nil {
		httputil.RespondError(w, http.StatusConflict, "Blocked by another session") // 409 Conflict
		return
	}

	responseTokens := make(map[string]string)
	for fileID, file := range session.Files {
		responseTokens[fileID] = file.Token
	}

	h.logger.Infof("Created SessionID: %s and File Tokens. Awaiting /upload requests.", session.SessionID)

	// --- Respond ---
	responseDto := model.PrepareUploadResponseDto{
		SessionID: session.SessionID,
		Files:     responseTokens,
	}
	httputil.RespondJSON(w, http.StatusOK, responseDto)
}

// PrepareUploadHandlerV1 handles POST /v1/prepare-upload requests (older protocol).
func (h *ReceiveHandler) PrepareUploadHandlerV1(w http.ResponseWriter, r *http.Request) {
	h.PrepareUploadHandlerV2(w, r)
}

// CancelHandler handles POST /v2/cancel requests.
func (h *ReceiveHandler) CancelHandler(w http.ResponseWriter, r *http.Request) {
	h.logger.Info("Received /cancel request")
	if r.Method != http.MethodPost {
		httputil.RespondError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	reqSessionId := r.URL.Query().Get("sessionId")
	if reqSessionId == "" {
		httputil.RespondError(w, http.StatusBadRequest, "Missing sessionId parameter")
		return
	}

	session := h.receiveService.GetSessionByID(reqSessionId)
	if session != nil {
		h.logger.Infof("Canceling session %s at user request.", reqSessionId)
		h.receiveService.CloseSession(reqSessionId)
		h.openDownloadDir()
	} else {
		// Session is already gone (completed or previously cancelled).
		// The LocalSend protocol always sends /cancel as a cleanup step after a
		// successful transfer, so this is the normal post-upload flow — return 200.
		h.logger.Infof("/cancel received for already-closed session %s — treating as success.", reqSessionId)
	}
	w.WriteHeader(http.StatusOK)
}

// sanitizeName strips ASCII control characters (0x00–0x1F) from filenames
// to prevent UI spoofing and terminal escape injection on display.
func sanitizeName(name string) string {
	return strings.Map(func(r rune) rune {
		if r <= 0x1F || r == 0x7F {
			return -1
		}
		return r
	}, name)
}

// openDownloadDir opens the download directory in the platform file manager
// when --open is set. It runs asynchronously and never blocks a transfer.
func (h *ReceiveHandler) openDownloadDir() {
	if !h.config.OpenDir || cli.IsContainer() {
		return
	}
	go func() {
		var cmd string
		var args []string
		// On Android/Termux, prefer termux-open so the directory opens in a
		// file manager rather than failing under XDG.
		if runtime.GOOS == "android" {
			if _, err := exec.LookPath("termux-open"); err == nil {
				cmd, args = "termux-open", []string{h.config.DownloadDir}
			}
		}
		if cmd == "" {
			switch runtime.GOOS {
			case "windows":
				cmd, args = "explorer.exe", []string{h.config.DownloadDir}
			case "darwin":
				cmd, args = "open", []string{h.config.DownloadDir}
			default:
				if _, err := exec.LookPath("xdg-open"); err != nil {
					h.logger.Debugf("No opener found in PATH, skip opening download dir")
					return
				}
				cmd, args = "xdg-open", []string{h.config.DownloadDir}
			}
		}
		if err := exec.Command(cmd, args...).Run(); err != nil {
			h.logger.Debugf("Failed to open download dir with %s: %v", cmd, err)
		}
	}()
}
