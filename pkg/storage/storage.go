package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bethropolis/localgo/pkg/logging"
)

// ErrChecksumMismatch reports that a stream's SHA-256 digest did not match
// the digest the sender declared. Callers use errors.Is to map it to the
// LocalSend v2.2 response code 422 (Unprocessable Entity).
var ErrChecksumMismatch = errors.New("SHA-256 checksum mismatch")

// Thread-safe pool of 32KB buffers for small files.
var smallBufferPool = sync.Pool{
	New: func() interface{} {
		b := make([]byte, 32*1024)
		return &b
	},
}

// Thread-safe pool of 256KB buffers for files over 10MB, reducing syscall overhead on fast LANs.
var largeBufferPool = sync.Pool{
	New: func() interface{} {
		b := make([]byte, 256*1024)
		return &b
	},
}

// CheckFreeSpace returns the available bytes on the volume containing the specified path.
func CheckFreeSpace(dirPath string) (uint64, error) {
	cleanPath := filepath.Clean(dirPath)
	if err := os.MkdirAll(cleanPath, 0755); err != nil {
		return 0, fmt.Errorf("failed to verify path: %w", err)
	}
	return getAvailableBytes(cleanPath)
}

// EnsureDirExists creates a directory if it doesn't exist.
func EnsureDirExists(path string) error {
	err := os.MkdirAll(path, 0755)
	if err != nil {
		return fmt.Errorf("failed to create directory %s: %w", path, err)
	}
	return nil
}

// SaveStreamToFile saves an io.Reader stream to a specified file path.
// It creates necessary directories.
// It reports progress via the onProgress callback (bytes written).
func SaveStreamToFile(stream io.Reader, filePath string, onProgress func(bytesWritten int64)) error {
	return SaveStreamToFileWithMetadata(stream, filePath, 0, nil, nil, nil, onProgress, nil)
}

// SaveStreamToFileWithMetadata saves an io.Reader stream and restores optional timestamps.
// If expectedSha256 is provided, the stream is verified against it after the copy succeeds.
// fileSize is used to select an optimal copy buffer size.
func SaveStreamToFileWithMetadata(stream io.Reader, filePath string, fileSize int64, modified *string, accessed *string, expectedSha256 *string, onProgress func(bytesWritten int64), logger *logging.Logger) error {
	dir := filepath.Dir(filePath)
	if err := EnsureDirExists(dir); err != nil {
		return err
	}

	// Write to a temporary file first, then atomically rename on success.
	// The temp name is unique per upload so concurrent transfers to the same
	// destination cannot truncate each other's in-flight data.
	outFile, err := os.CreateTemp(dir, ".localgo-*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	tempPath := outFile.Name()

	cleanup := true
	defer func() {
		outFile.Close()
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()

	progressWriter := &ProgressWriter{
		Writer:     outFile,
		OnProgress: onProgress,
	}

	// Select buffer pool based on file size
	pool := &smallBufferPool
	if fileSize > 10*1024*1024 {
		pool = &largeBufferPool
	}
	bufPtr := pool.Get().(*[]byte)
	defer pool.Put(bufPtr)

	// Optional SHA-256 hashing via TeeReader
	var hasher hash.Hash
	var hashingReader io.Reader = stream
	if expectedSha256 != nil && *expectedSha256 != "" {
		hasher = sha256.New()
		hashingReader = io.TeeReader(stream, hasher)
	}

	_, err = io.CopyBuffer(progressWriter, hashingReader, *bufPtr)
	if err != nil {
		return fmt.Errorf("failed to copy stream: %w", err)
	}

	if err := outFile.Close(); err != nil {
		return fmt.Errorf("failed to close temp file: %w", err)
	}

	// Verify SHA-256 checksum if the sender provided one
	if hasher != nil {
		calculatedHash := hex.EncodeToString(hasher.Sum(nil))
		if calculatedHash != *expectedSha256 {
			return fmt.Errorf("%w: got %s, expected %s", ErrChecksumMismatch, calculatedHash, *expectedSha256)
		}
		if logger != nil {
			logger.Infow("SHA-256 integrity verified", "path", filePath)
		}
	}

	// Apply timestamps to the temp file before promotion
	if modified != nil || accessed != nil {
		mtime := time.Now()
		atime := time.Now()

		if modified != nil {
			if t, err := time.Parse(time.RFC3339, *modified); err == nil {
				mtime = t
			} else {
				if logger != nil {
					logger.Warnw("Failed to parse modified time", "time", *modified, "error", err)
				}
			}
		}

		if accessed != nil {
			if t, err := time.Parse(time.RFC3339, *accessed); err == nil {
				atime = t
			} else if modified != nil {
				atime = mtime
			} else {
				if logger != nil {
					logger.Warnw("Failed to parse accessed time", "time", *accessed, "error", err)
				}
			}
		}

		if err := os.Chtimes(tempPath, atime, mtime); err != nil {
			if logger != nil {
				logger.Warnw("Failed to apply timestamps", "path", filePath, "error", err)
			}
		}
	}

	// Atomically promote temp file to final path
	if err := os.Rename(tempPath, filePath); err != nil {
		return fmt.Errorf("failed to finalize transfer: %w", err)
	}
	cleanup = false

	if logger != nil {
		logger.Infow("Successfully saved stream", "path", filePath)
	}
	return nil
}

// ProgressWriter is a wrapper around io.Writer that calls a callback on Write.
type ProgressWriter struct {
	Writer       io.Writer
	BytesWritten int64
	OnProgress   func(bytesWritten int64)
}

// Write implements the io.Writer interface.
func (pw *ProgressWriter) Write(p []byte) (n int, err error) {
	n, err = pw.Writer.Write(p)
	pw.BytesWritten += int64(n)
	if pw.OnProgress != nil {
		pw.OnProgress(pw.BytesWritten)
	}
	return n, err
}

// ResolveDuplicateFilename finds an available filename by appending numbers if the file exists.
func ResolveDuplicateFilename(dir, baseName string) string {
	ext := filepath.Ext(baseName)
	nameWithoutExt := strings.TrimSuffix(baseName, ext)

	candidate := filepath.Join(dir, baseName)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}

	for i := 1; i <= 999; i++ {
		newName := fmt.Sprintf("%s (%d)%s", nameWithoutExt, i, ext)
		candidate = filepath.Join(dir, newName)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}

	// Fallback to avoid silent overwrite if (1) through (999) are all taken
	randomBytes := make([]byte, 3)
	if _, err := rand.Read(randomBytes); err != nil {
		newName := fmt.Sprintf("%s_%d%s", nameWithoutExt, time.Now().UnixNano(), ext)
		return filepath.Join(dir, newName)
	}
	newName := fmt.Sprintf("%s_%s%s", nameWithoutExt, hex.EncodeToString(randomBytes), ext)
	return filepath.Join(dir, newName)
}

// ReserveDuplicateFilename atomically claims an unused filename in dir by
// creating an empty placeholder with O_EXCL. Callers stage the content in a
// temp file and rename it over the placeholder, so two concurrent uploads can
// never resolve to the same destination. On failure the caller should remove
// the returned placeholder.
func ReserveDuplicateFilename(dir, baseName string) (string, error) {
	if err := EnsureDirExists(dir); err != nil {
		return "", err
	}

	ext := filepath.Ext(baseName)
	nameWithoutExt := strings.TrimSuffix(baseName, ext)

	for i := 0; i <= 999; i++ {
		name := baseName
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", nameWithoutExt, i, ext)
		}
		candidate := filepath.Join(dir, name)
		f, err := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err == nil {
			f.Close()
			return candidate, nil
		}
		if !os.IsExist(err) {
			return "", err
		}
	}

	randomBytes := make([]byte, 3)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", fmt.Errorf("no free filename for %s", baseName)
	}
	candidate := filepath.Join(dir, fmt.Sprintf("%s_%s%s", nameWithoutExt, hex.EncodeToString(randomBytes), ext))
	f, err := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return "", err
	}
	f.Close()
	return candidate, nil
}
