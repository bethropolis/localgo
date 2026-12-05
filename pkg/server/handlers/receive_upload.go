package handlers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/bethropolis/localgo/pkg/clipboard"
	"github.com/bethropolis/localgo/pkg/events"
	"github.com/bethropolis/localgo/pkg/history"
	"github.com/bethropolis/localgo/pkg/httputil"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/server/services"
	"github.com/bethropolis/localgo/pkg/storage"
)

func (h *ReceiveHandler) UploadHandlerV2(w http.ResponseWriter, r *http.Request) {
	if h.shutdownCtx.Err() != nil {
		h.logger.Warn("Rejecting /upload — server is shutting down")
		httputil.RespondError(w, http.StatusServiceUnavailable, "Server shutting down")
		return
	}

	h.logger.Info("Received /upload request")
	if r.Method != http.MethodPost {
		httputil.RespondError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}

	// --- Get Query Params ---
	query := r.URL.Query()
	reqSessionId := query.Get("sessionId")
	reqFileId := query.Get("fileId")
	reqToken := query.Get("token")
	reqIP, _, _ := net.SplitHostPort(r.RemoteAddr)

	if reqSessionId == "" || reqFileId == "" || reqToken == "" {
		httputil.RespondError(w, http.StatusBadRequest, "Missing query parameters (sessionId, fileId, token)")
		return
	}

	// --- Atomic Claim: validates session, IP, fileId, token under mutex ---
	dto, sender, err := h.receiveService.ClaimFile(reqSessionId, reqFileId, reqToken, reqIP)
	if err != nil {
		h.logger.Warnf("/upload claim failed for session=%s file=%s from %s: %v", reqSessionId, reqFileId, reqIP, err)
		switch {
		case errors.Is(err, services.ErrSessionNotFound):
			httputil.RespondError(w, http.StatusForbidden, "Invalid session ID")
		case errors.Is(err, services.ErrIPMismatch):
			httputil.RespondError(w, http.StatusForbidden, fmt.Sprintf("Invalid IP address: %s", reqIP))
		case errors.Is(err, services.ErrInvalidFileToken):
			httputil.RespondError(w, http.StatusForbidden, "Invalid fileId or token")
		case errors.Is(err, services.ErrAlreadyUploading), errors.Is(err, services.ErrAlreadyCompleted):
			httputil.RespondError(w, http.StatusConflict, "File already being uploaded")
		default:
			httputil.RespondError(w, http.StatusForbidden, "Invalid request")
		}
		return
	}

	// --- File Saving ---
	// Normalize incoming filenames: convert Windows backslashes to forward
	// slashes so cross-OS directory transfers create correct subdirectories.
	// filepath.ToSlash is a no-op for backslashes on Unix, so replace them
	// explicitly.
	rawFileName := strings.ReplaceAll(dto.FileName, "\\", "/")

	// Validate containment before creating anything on disk.
	basePath := filepath.Clean(filepath.Join(h.config.DownloadDir, rawFileName))
	downloadDir := filepath.Clean(h.config.DownloadDir)
	if basePath == downloadDir ||
		(!strings.HasPrefix(basePath, downloadDir+string(filepath.Separator))) {
		h.logger.Errorf("Path traversal attempt detected: %s -> %s", rawFileName, basePath)
		h.receiveService.FailFile(reqSessionId, reqFileId)
		httputil.RespondError(w, http.StatusBadRequest, "Invalid filename")
		return
	}

	var trackProgress func(int64)
	progress := h.receiveService.GetSessionProgress(reqSessionId)
	if !h.config.Quiet && progress != nil {
		displayName := dto.FileName
		if dto.Preview != nil && *dto.Preview != "" {
			preview := *dto.Preview
			if len(preview) > 20 {
				preview = preview[:20] + "…"
			}
			displayName = preview
		}
		trackProgress = progress.AddBar(displayName, dto.Size)
	}

	// --- Progress Callback ---
	// Progress events are published regardless of the TUI so SSE consumers
	// see them even in --quiet mode; they are throttled to whole percents.
	onProgress := func(bytesWritten int64) {
		if trackProgress != nil {
			trackProgress(bytesWritten)
		}
		h.publishProgress(rawFileName, bytesWritten, dto.Size)
	}

	// --- Body Size Limit ---
	// Cap body to the declared file size to prevent disk DoS.
	if dto.Size < 0 {
		h.receiveService.FailFile(reqSessionId, reqFileId)
		httputil.RespondError(w, http.StatusBadRequest, "Invalid file size")
		return
	}
	limit := dto.Size
	if h.config.MaxFileSize > 0 && limit > h.config.MaxFileSize {
		limit = h.config.MaxFileSize
	}
	bodyReader := io.LimitReader(r.Body, limit)
	bodyReader = &shutdownAwareReader{Reader: bodyReader, ctx: h.shutdownCtx}
	defer r.Body.Close()

	var modified, accessed *string
	if dto.Metadata != nil {
		modified = dto.Metadata.Modified
		accessed = dto.Metadata.Accessed
	}

	// --- Text/Clipboard Handling ---
	// Only treat the upload as a clipboard message when the sender embedded
	// the full content in Preview (the LocalSend clipboard-message signal,
	// also used by `send --clipboard`/`--stdin`). A real text FILE (no
	// Preview, or a Preview smaller than the payload such as a thumbnail)
	// must always land on disk — otherwise both sides report success while
	// no file appears in the download directory.
	isClipboardMessage := dto.Preview != nil && int64(len(*dto.Preview)) >= dto.Size
	if strings.HasPrefix(dto.FileType, "text/plain") && isClipboardMessage && !h.config.NoClipboard {
		limited := io.LimitReader(bodyReader, maxTextSize+1)
		textBytes, readErr := io.ReadAll(limited)

		if readErr != nil {
			h.logger.Errorf("Error reading text body for clipboard (file %s): %v", dto.FileName, readErr)
			h.receiveService.FailFile(reqSessionId, reqFileId)
			httputil.RespondError(w, http.StatusInternalServerError, "Failed to read text content")
			return
		}

		text := string(textBytes)

		if int64(len(textBytes)) > maxTextSize {
			h.logger.Warnf("Text transfer too large for clipboard (%d bytes), saving to file", len(textBytes))
		} else if clipErr := clipboard.Write(text); clipErr == nil {
			preview := text
			if len(preview) > 80 {
				preview = preview[:80] + "…"
			}
			h.logger.Infof("Copied text to clipboard from %s: %q", dto.FileName, preview)
			onProgress(dto.Size)
			h.receiveService.CompleteFile(reqSessionId, reqFileId)
			h.logTransfer(sender.Alias, sender.IP, rawFileName, "<clipboard>", int64(len(textBytes)), dto.FileType, history.StatusClipboard)
			h.runExecHook("<clipboard>", rawFileName, sender.Alias, sender.IP, int64(len(textBytes)))
			w.WriteHeader(http.StatusOK)
			return
		} else {
			h.logger.Warnf("Clipboard unavailable (%v), saving text as file instead", clipErr)
		}

		// Fall-back: save the full stream as a file.
		savedPath, err := h.saveTextAsFileTo(sender, reqSessionId, reqFileId, rawFileName, bodyReader, textBytes, dto.Size, dto.SHA256, modified, accessed, onProgress)
		if err != nil {
			h.receiveService.FailFile(reqSessionId, reqFileId)
			if strings.Contains(err.Error(), "invalid filename") {
				httputil.RespondError(w, http.StatusBadRequest, "Invalid filename")
				return
			}
			httputil.RespondError(w, http.StatusInternalServerError, "Failed to save file")
			return
		}
		h.receiveService.CompleteFile(reqSessionId, reqFileId)
		h.publishComplete(rawFileName, sender.Alias, sender.IP, savedPath, dto.Size, dto.FileType)
		if h.receiveService.GetSessionByID(reqSessionId) == nil {
			h.openDownloadDir()
		}
		w.WriteHeader(http.StatusOK)
		return
	}

	// --- Reserve Destination ---
	// Claim the filename atomically only when a file is actually written, so
	// clipboard-only messages never leave a placeholder behind. Reserving
	// prevents concurrent uploads from resolving to the same destination.
	var destinationPath string
	reserved := false
	switch h.config.FileConflictResolve {
	case "skip":
		destinationPath = basePath
		if err := storage.EnsureDirExists(filepath.Dir(destinationPath)); err != nil {
			h.receiveService.FailFile(reqSessionId, reqFileId)
			httputil.RespondError(w, http.StatusInternalServerError, "Failed to prepare destination")
			return
		}
		f, err := os.OpenFile(destinationPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if os.IsExist(err) {
			h.logger.Infof("Skipping file transfer for existing file %s (file_conflict_resolution=skip)", rawFileName)
			h.receiveService.CompleteFile(reqSessionId, reqFileId)
			w.WriteHeader(http.StatusOK)
			return
		}
		if err != nil {
			h.receiveService.FailFile(reqSessionId, reqFileId)
			httputil.RespondError(w, http.StatusInternalServerError, "Failed to reserve destination")
			return
		}
		f.Close()
		reserved = true
	case "overwrite":
		destinationPath = basePath
		if err := storage.EnsureDirExists(filepath.Dir(destinationPath)); err != nil {
			h.receiveService.FailFile(reqSessionId, reqFileId)
			httputil.RespondError(w, http.StatusInternalServerError, "Failed to prepare destination")
			return
		}
	default:
		var err error
		destinationPath, err = storage.ReserveDuplicateFilename(filepath.Dir(basePath), filepath.Base(basePath))
		if err != nil {
			h.logger.Errorf("Failed to reserve destination for %s: %v", rawFileName, err)
			h.receiveService.FailFile(reqSessionId, reqFileId)
			httputil.RespondError(w, http.StatusInternalServerError, "Failed to reserve destination")
			return
		}
		reserved = true
	}
	h.logger.Infof("Starting save for file: %s (ID: %s) to %s", dto.FileName, reqFileId, destinationPath)

	// --- Binary File Save ---
	err = storage.SaveStreamToFileWithMetadata(bodyReader, destinationPath, dto.Size, modified, accessed, dto.SHA256, onProgress, h.logger)
	if err != nil {
		// Release the reserved placeholder so a retry can claim the name.
		if reserved {
			_ = os.Remove(destinationPath)
		}
		// A digest mismatch is not a server error: the payload arrived intact
		// but does not match what the sender declared. LocalSend v2.2 §4.2
		// requires 422 Unprocessable Entity for this case.
		if errors.Is(err, storage.ErrChecksumMismatch) {
			h.logger.Errorf("Integrity check failed for %s (ID: %s): %v", dto.FileName, reqFileId, err)
			h.receiveService.FailFile(reqSessionId, reqFileId)
			h.logTransfer(sender.Alias, sender.IP, rawFileName, destinationPath, dto.Size, dto.FileType, history.StatusFailed)
			httputil.RespondError(w, http.StatusUnprocessableEntity, "Checksum mismatch: file failed integrity verification")
			return
		}
		h.logger.Errorf("Error saving file %s (ID: %s): %v", dto.FileName, reqFileId, err)
		h.receiveService.FailFile(reqSessionId, reqFileId)
		h.logTransfer(sender.Alias, sender.IP, rawFileName, destinationPath, dto.Size, dto.FileType, history.StatusFailed)
		httputil.RespondError(w, http.StatusInternalServerError, "Failed to save file")
		return
	}

	// --- Success ---
	h.logger.Infof("Finished saving file: %s (ID: %s)", dto.FileName, reqFileId)
	h.receiveService.CompleteFile(reqSessionId, reqFileId)
	if h.receiveService.GetSessionByID(reqSessionId) == nil {
		h.openDownloadDir()
	}
	h.logTransfer(sender.Alias, sender.IP, rawFileName, destinationPath, dto.Size, dto.FileType, history.StatusReceived)
	h.runExecHook(destinationPath, rawFileName, sender.Alias, sender.IP, dto.Size)
	h.publishComplete(rawFileName, sender.Alias, sender.IP, destinationPath, dto.Size, dto.FileType)
	w.WriteHeader(http.StatusOK)
}

// progressEventStep is the minimum percent change between published progress
// events, keeping SSE traffic bounded for large files.
const progressEventStep = 1

// publishProgress streams a throttled progress event for a file.
func (h *ReceiveHandler) publishProgress(fileName string, written, total int64) {
	if h.broker == nil {
		return
	}
	var percent float64
	if total > 0 {
		percent = float64(written) / float64(total) * 100
		marker := int64(percent / progressEventStep)
		h.progressMu.Lock()
		prev, seen := h.lastProgress[fileName]
		// Always publish the final byte count.
		if seen && marker == prev && written < total {
			h.progressMu.Unlock()
			return
		}
		h.lastProgress[fileName] = marker
		h.progressMu.Unlock()
	}
	h.broker.Publish(events.TypeTransferProgress, map[string]interface{}{
		"file":    fileName,
		"bytes":   written,
		"total":   total,
		"percent": percent,
	})
}

// publishComplete streams the terminal event for a finished transfer.
func (h *ReceiveHandler) publishComplete(fileName, senderAlias, senderIP, path string, size int64, fileType string) {
	if h.broker == nil {
		return
	}
	h.progressMu.Lock()
	delete(h.lastProgress, fileName)
	h.progressMu.Unlock()
	h.broker.Publish(events.TypeTransferComplete, map[string]interface{}{
		"file":        fileName,
		"senderAlias": senderAlias,
		"senderIp":    senderIP,
		"path":        path,
		"size":        size,
		"fileType":    fileType,
	})
}

// saveTextAsFileTo saves text content as a file when clipboard is unavailable or text is too large.
// It returns the saved path on success; the caller writes the HTTP status and calls CompleteFile.
func (h *ReceiveHandler) saveTextAsFileTo(sender model.DeviceInfo, reqSessionId, reqFileId, rawFileName string, bodyReader io.Reader, textBytes []byte, declaredSize int64, expectedSha256 *string, modified, accessed *string, onProgress func(int64)) (string, error) {
	var combinedReader io.Reader
	if int64(len(textBytes)) > maxTextSize {
		combinedReader = io.MultiReader(bytes.NewReader(textBytes), bodyReader)
	} else {
		combinedReader = bytes.NewReader(textBytes)
	}
	var destinationPath string
	reserved := false
	basePath := filepath.Clean(filepath.Join(h.config.DownloadDir, rawFileName))
	downloadDir := filepath.Clean(h.config.DownloadDir)
	if basePath == downloadDir || !strings.HasPrefix(basePath, downloadDir+string(filepath.Separator)) {
		h.logger.Errorf("Path traversal attempt detected in text fallback: %s", rawFileName)
		return "", fmt.Errorf("invalid filename")
	}

	switch h.config.FileConflictResolve {
	case "skip":
		destinationPath = basePath
		if _, err := os.Stat(destinationPath); err == nil {
			h.logger.Infof("Skipping text file %s (file_conflict_resolution=skip)", rawFileName)
			return "", nil
		}
	case "overwrite":
		destinationPath = basePath
		if err := storage.EnsureDirExists(filepath.Dir(destinationPath)); err != nil {
			return "", err
		}
	default:
		var err error
		destinationPath, err = storage.ReserveDuplicateFilename(filepath.Dir(basePath), filepath.Base(basePath))
		if err != nil {
			return "", err
		}
		reserved = true
	}

	savErr := storage.SaveStreamToFileWithMetadata(
		combinedReader, destinationPath, declaredSize, modified, accessed, expectedSha256, onProgress, h.logger,
	)
	if savErr != nil {
		if reserved {
			_ = os.Remove(destinationPath)
		}
		h.logger.Errorf("Error saving text file %s: %v", rawFileName, savErr)
		h.logTransfer(sender.Alias, sender.IP, rawFileName, destinationPath, declaredSize, "text/plain", history.StatusFailed)
		return "", fmt.Errorf("failed to save file: %w", savErr)
	}
	h.logger.Infof("Saved text as file: %s", destinationPath)
	h.logTransfer(sender.Alias, sender.IP, rawFileName, destinationPath, declaredSize, "text/plain", history.StatusReceived)
	h.runExecHook(destinationPath, rawFileName, sender.Alias, sender.IP, declaredSize)
	return destinationPath, nil
}

// shutdownAwareReader aborts Read when the shutdown context is cancelled,
// allowing in-flight uploads to terminate promptly on Ctrl+C so the server
// shuts down within the graceful timeout instead of hitting deadline exceeded.
type shutdownAwareReader struct {
	io.Reader
	ctx context.Context
}

func (r *shutdownAwareReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}
