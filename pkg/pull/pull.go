// Package pull implements the client side of the LocalSend reverse/download
// API used by `localgo pull`.
package pull

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/discovery"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/ratelimit"
	"github.com/bethropolis/localgo/pkg/send"
	"github.com/bethropolis/localgo/pkg/storage"
	"golang.org/x/term"
)

// Options configures a pull.
type Options struct {
	From        string
	Dir         string
	PIN         string
	Port        int
	Timeout     time.Duration
	All         bool
	Files       []string
	Concurrency int
	RateLimit   int64
}

var errSkip = errors.New("skip existing file")

// Pull discovers a download-capable device, prepares a download session, and
// saves the selected files into Options.Dir.
func Pull(ctx context.Context, cfg *config.Config, opts Options, logger *logging.Logger) error {
	if logger == nil {
		logger = logging.NewQuiet()
	}
	if opts.Dir == "" {
		opts.Dir = cfg.DownloadDir
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 4
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	// The prepare-download PIN retry belongs to the overall pull, not a
	// single request, so allow it well past the discovery timeout.
	prepCtx := context.WithoutCancel(ctx)

	device, err := resolveDevice(ctx, cfg, opts, logger)
	if err != nil {
		return err
	}
	if err := send.VerifyDeviceFingerprint(discovery.NewPeerCache(logger), device); err != nil {
		return err
	}

	client, scheme, err := newClient(cfg, device)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()

	session, pin, err := prepareDownload(prepCtx, client, device, scheme, opts.PIN)
	if err != nil {
		return err
	}

	selected, err := selectFiles(session.Files, opts)
	if err != nil {
		return err
	}
	if len(selected) == 0 {
		return fmt.Errorf("no files selected")
	}

	var total int64
	for _, f := range selected {
		total += f.Size
	}
	if free, err := storage.CheckFreeSpace(opts.Dir); err == nil {
		const safety = 50 * 1024 * 1024
		if free < uint64(total)+safety {
			return fmt.Errorf("not enough disk space: need %s, have %s", cli.FormatBytes(total), cli.FormatBytes(int64(free)))
		}
	}

	var limiter *ratelimit.Limiter
	if opts.RateLimit > 0 {
		limiter = ratelimit.New(opts.RateLimit)
	}

	var mp *cli.MultiProgress
	if !cli.JSONMode() {
		mp = cli.NewMultiProgress(int64(len(selected)))
	}

	sem := make(chan struct{}, opts.Concurrency)
	var wg sync.WaitGroup
	errCh := make(chan error, len(selected))

	for _, file := range selected {
		wg.Add(1)
		go func(file model.FileDto) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var track func(int64)
			if mp != nil {
				track = mp.AddBar(file.FileName, file.Size)
			}
			if cli.JSONMode() {
				cli.EmitEvent(cli.IPCEvent{Type: cli.EventTransferStart, File: file.FileName, Total: file.Size})
			}
			if err := downloadFile(ctx, client, device, scheme, session.SessionID, pin, file, opts, limiter, track, logger); err != nil {
				cli.EmitEvent(cli.IPCEvent{Type: cli.EventError, File: file.FileName, Error: err.Error()})
				errCh <- err
				return
			}
			if cli.JSONMode() {
				cli.EmitEvent(cli.IPCEvent{Type: cli.EventFileComplete, File: file.FileName, Bytes: file.Size, Total: file.Size, Percent: 100})
			}
		}(file)
	}
	wg.Wait()
	close(errCh)

	var firstErr error
	for err := range errCh {
		if firstErr == nil {
			firstErr = err
		}
	}
	if mp != nil {
		if firstErr != nil {
			mp.Abort()
		} else {
			mp.ForceComplete()
		}
		mp.Wait()
	}
	if firstErr != nil {
		return fmt.Errorf("pull failed: %w", firstErr)
	}
	cli.EmitEvent(cli.IPCEvent{Type: cli.EventSuccess})
	return nil
}

func resolveDevice(ctx context.Context, cfg *config.Config, opts Options, logger *logging.Logger) (*model.Device, error) {
	if opts.From != "" && looksLikeAddress(opts.From) {
		ip, port, err := parseAddress(opts.From, opts.Port)
		if err != nil {
			return nil, err
		}
		if port == 0 {
			port = cfg.Port
		}
		dev, err := discovery.NewHTTPDiscovery(nil, cfg.ToRegisterDto(), nil, logger).FetchDeviceInfo(ctx, ip, port)
		if err != nil {
			return nil, fmt.Errorf("cannot reach %s: %w", opts.From, err)
		}
		dev.IP = ip.String()
		dev.Port = port
		return dev, nil
	}

	devices, err := discovery.DiscoverDevices(ctx, discovery.DefaultServiceConfig(), cfg, cfg.HttpsEnabled)
	if err != nil {
		return nil, fmt.Errorf("discovery failed: %w", err)
	}
	var downloadable []*model.Device
	for _, d := range devices {
		if d.Download {
			downloadable = append(downloadable, d)
		}
	}
	if len(downloadable) == 0 {
		return nil, fmt.Errorf("no download-capable devices found")
	}
	if opts.From != "" {
		dev, err := send.MatchRecipient(downloadable, opts.From)
		if err != nil {
			return nil, err
		}
		if dev == nil {
			return nil, fmt.Errorf("no device matching %q", opts.From)
		}
		return dev, nil
	}
	if cli.JSONMode() || !isTTY() {
		return nil, fmt.Errorf("multiple devices found; specify --from")
	}
	dev := cli.PickDevice(downloadable, cfg.Private)
	if dev == nil {
		return nil, fmt.Errorf("no device selected")
	}
	return dev, nil
}

func looksLikeAddress(s string) bool {
	if net.ParseIP(s) != nil {
		return true
	}
	_, _, err := net.SplitHostPort(s)
	return err == nil
}

func parseAddress(s string, defaultPort int) (net.IP, int, error) {
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		host = s
		portStr = ""
	}
	ip := net.ParseIP(host)
	if ip == nil {
		ips, lookupErr := net.LookupIP(host)
		if lookupErr != nil || len(ips) == 0 {
			return nil, 0, fmt.Errorf("invalid address %q", s)
		}
		ip = ips[0]
	}
	port := defaultPort
	if portStr != "" {
		p, convErr := strconv.Atoi(portStr)
		if convErr != nil {
			return nil, 0, fmt.Errorf("invalid port in %q", s)
		}
		port = p
	}
	return ip, port, nil
}

func newClient(cfg *config.Config, device *model.Device) (*http.Client, string, error) {
	client := &http.Client{}
	if device.Protocol != model.ProtocolTypeHTTPS {
		return client, "http", nil
	}

	var getCert func(*tls.CertificateRequestInfo) (*tls.Certificate, error)
	if cfg.SecurityContext != nil {
		fn, err := cfg.SecurityContext.ClientCertificateFunc()
		if err != nil {
			return nil, "", fmt.Errorf("load client certificate: %w", err)
		}
		getCert = fn
	}
	tlsCfg := &tls.Config{InsecureSkipVerify: true, GetClientCertificate: getCert}
	if device.Fingerprint != "" {
		expected := device.Fingerprint
		tlsCfg.VerifyConnection = func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return fmt.Errorf("no peer certificate presented")
			}
			sum := sha256.Sum256(state.PeerCertificates[0].Raw)
			if !strings.EqualFold(hex.EncodeToString(sum[:]), expected) {
				return fmt.Errorf("TLS certificate fingerprint mismatch")
			}
			return nil
		}
	}
	tr := &http.Transport{TLSClientConfig: tlsCfg}
	client.Transport = tr
	return client, "https", nil
}

func prepareDownload(ctx context.Context, client *http.Client, device *model.Device, scheme, pin string) (*model.ReceiveRequestResponseDto, string, error) {
	for attempt := 0; attempt < 2; attempt++ {
		endpoint := fmt.Sprintf("%s://%s/api/localsend/v2/prepare-download", scheme, net.JoinHostPort(device.IP, strconv.Itoa(device.Port)))
		if pin != "" {
			endpoint += "?pin=" + url.QueryEscape(pin)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
		if err != nil {
			return nil, pin, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, pin, fmt.Errorf("prepare-download: %w", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()

		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			entered, ok := send.PromptForPIN(fmt.Sprintf("%s requires a PIN", device.Alias))
			if !ok {
				return nil, pin, fmt.Errorf("PIN required")
			}
			pin = entered
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, pin, fmt.Errorf("prepare-download failed: %s", resp.Status)
		}
		var out model.ReceiveRequestResponseDto
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, pin, fmt.Errorf("decode prepare-download: %w", err)
		}
		return &out, pin, nil
	}
	return nil, pin, fmt.Errorf("PIN required")
}

func selectFiles(files map[string]model.FileDto, opts Options) ([]model.FileDto, error) {
	all := make([]model.FileDto, 0, len(files))
	for _, f := range files {
		all = append(all, f)
	}
	if len(opts.Files) > 0 {
		var out []model.FileDto
		for _, f := range all {
			for _, pattern := range opts.Files {
				if ok, _ := filepath.Match(pattern, f.FileName); ok {
					out = append(out, f)
					break
				}
			}
		}
		return out, nil
	}
	return all, nil
}

func downloadFile(ctx context.Context, client *http.Client, device *model.Device, scheme, sessionID, pin string, file model.FileDto, opts Options, limiter *ratelimit.Limiter, track func(int64), logger *logging.Logger) error {
	dest, reserved, err := reserveDestination(opts.Dir, file.FileName, "rename")
	if errors.Is(err, errSkip) {
		logger.Infof("Skipping existing file %s", file.FileName)
		return nil
	}
	if err != nil {
		return err
	}
	if reserved {
		defer func() {
			if reserved {
				_ = os.Remove(dest)
			}
		}()
	}

	endpoint := fmt.Sprintf("%s://%s/api/localsend/v2/download?sessionId=%s&fileId=%s",
		scheme, net.JoinHostPort(device.IP, strconv.Itoa(device.Port)), url.QueryEscape(sessionID), url.QueryEscape(file.ID))
	if pin != "" {
		endpoint += "&pin=" + url.QueryEscape(pin)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", file.FileName, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", file.FileName, resp.Status)
	}

	var body io.Reader = resp.Body
	if limiter != nil {
		body = ratelimit.NewReaderWithLimiter(ctx, body, limiter)
	}

	var modified, accessed *string
	if file.Metadata != nil {
		modified = file.Metadata.Modified
		accessed = file.Metadata.Accessed
	}
	if err := storage.SaveStreamToFileWithMetadata(body, dest, file.Size, modified, accessed, file.SHA256, track, logger); err != nil {
		return fmt.Errorf("save %s: %w", file.FileName, err)
	}
	reserved = false
	logger.Infof("Saved %s to %s", file.FileName, dest)
	return nil
}

func reserveDestination(dir, name, mode string) (string, bool, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	name = sanitizeName(name)
	base := filepath.Clean(filepath.Join(dir, name))
	cleanDir := filepath.Clean(dir)
	if base == cleanDir || !strings.HasPrefix(base, cleanDir+string(filepath.Separator)) {
		return "", false, fmt.Errorf("refusing unsafe path %q", name)
	}
	if err := os.MkdirAll(filepath.Dir(base), 0755); err != nil {
		return "", false, err
	}
	switch mode {
	case "overwrite":
		return base, false, nil
	case "skip":
		f, err := os.OpenFile(base, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if os.IsExist(err) {
			return base, false, errSkip
		}
		if err != nil {
			return "", false, err
		}
		f.Close()
		return base, true, nil
	default:
		p, err := storage.ReserveDuplicateFilename(filepath.Dir(base), filepath.Base(base))
		return p, err == nil, err
	}
}

func sanitizeName(name string) string {
	return strings.Map(func(r rune) rune {
		if r <= 0x1F || r == 0x7F {
			return -1
		}
		return r
	}, name)
}

func isTTY() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}
