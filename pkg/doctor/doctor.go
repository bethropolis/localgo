// Package doctor runs structured, read-only diagnostics for a LocalGo setup.
package doctor

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/bethropolis/localgo/pkg/clipboard"
	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/discovery"
	"github.com/bethropolis/localgo/pkg/ipc"
	"github.com/bethropolis/localgo/pkg/network"
	"github.com/bethropolis/localgo/pkg/storage"
)

// Status is the outcome of a single check.
type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

// CheckResult is one diagnostic finding.
type CheckResult struct {
	Name    string `json:"name"`
	Status  Status `json:"status"`
	Summary string `json:"summary"`
	Hint    string `json:"hint,omitempty"`
}

// Options tunes which checks run.
type Options struct {
	// Port is the port to probe (defaults to the config port).
	Port int
}

// Run executes every check and returns the results in display order.
func Run(ctx context.Context, cfg *config.Config, opts Options) []CheckResult {
	port := cfg.Port
	if opts.Port > 0 {
		port = opts.Port
	}
	results := []CheckResult{
		checkConfig(cfg),
		checkNetwork(),
		checkPort(ctx, port),
		checkMulticast(ctx, cfg, port),
		checkDownloadDir(cfg),
		checkClipboard(cfg),
		checkNotifications(cfg),
		checkDaemon(ctx),
	}
	return results
}

// HasFailure reports whether any check failed (used for the exit code).
func HasFailure(results []CheckResult) bool {
	for _, r := range results {
		if r.Status == StatusFail {
			return true
		}
	}
	return false
}

func checkConfig(cfg *config.Config) CheckResult {
	r := CheckResult{Name: "Config & security context"}
	if cfg.SecurityContext == nil {
		r.Status = StatusFail
		r.Summary = "no security context loaded"
		r.Hint = "run any command to regenerate certificates, or check LOCALSEND_SECURITY_DIR"
		return r
	}
	if cfg.SecurityContext.Certificate == "" || cfg.SecurityContext.PrivateKey == "" {
		r.Status = StatusFail
		r.Summary = "TLS certificate or key is missing"
		r.Hint = "remove the security context file and restart to regenerate"
		return r
	}
	fp := cfg.GetFingerprint()
	if fp == "" {
		r.Status = StatusWarn
		r.Summary = "certificate present but fingerprint is empty"
		return r
	}

	if expiry, err := certificateExpiry(cfg.SecurityContext.Certificate); err == nil {
		days := int(time.Until(expiry).Hours() / 24)
		switch {
		case days < 0:
			r.Status = StatusFail
			r.Summary = fmt.Sprintf("certificate expired on %s", expiry.Format("2006-01-02"))
			r.Hint = "delete the security context and restart to generate a new certificate"
			return r
		case days < 30:
			r.Status = StatusWarn
			r.Summary = fmt.Sprintf("certificate expires in %d day(s)", days)
			return r
		}
	}

	r.Status = StatusOK
	r.Summary = fmt.Sprintf("loaded (fingerprint %.12s...)", fp)
	return r
}

func certificateExpiry(pemCert string) (time.Time, error) {
	block, _ := pem.Decode([]byte(pemCert))
	if block == nil {
		return time.Time{}, fmt.Errorf("no PEM certificate found")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}, err
	}
	return leaf.NotAfter, nil
}

func checkNetwork() CheckResult {
	r := CheckResult{Name: "Network interfaces"}
	ifaces, err := network.EnumerateInterfaces()
	if err != nil {
		r.Status = StatusFail
		r.Summary = fmt.Sprintf("cannot enumerate interfaces: %v", err)
		return r
	}
	ips, _ := network.GetLocalIPAddresses()
	primary := ""
	if p, err := network.PrimaryLANIP(); err == nil && p != nil {
		primary = p.String()
	}
	if len(ips) == 0 {
		r.Status = StatusWarn
		r.Summary = "no local IPv4 addresses found"
		r.Hint = "connect to a network; discovery and transfers need a LAN address"
		return r
	}
	r.Status = StatusOK
	r.Summary = fmt.Sprintf("%d interface(s), addresses %v (primary %s)", len(ifaces), ips, primary)
	return r
}

func checkPort(ctx context.Context, port int) CheckResult {
	r := CheckResult{Name: "Port availability"}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err == nil {
		ln.Close()
		r.Status = StatusOK
		r.Summary = fmt.Sprintf("port %d is free to bind", port)
		return r
	}

	// Busy: is a LocalGo server answering instead?
	if discovery.TCPPreProbe(ctx, net.ParseIP("127.0.0.1"), port) {
		if info, infoErr := probeServer(ctx, port); infoErr == nil {
			r.Status = StatusOK
			r.Summary = fmt.Sprintf("port %d in use by a running LocalGo server (%s)", port, info)
			return r
		}
	}
	r.Status = StatusWarn
	r.Summary = fmt.Sprintf("port %d is in use by another process", port)
	r.Hint = "stop the other process or run with --port <other>"
	return r
}

// probeServer asks a running server on 127.0.0.1:port who it is, trying
// HTTPS (self-signed) then HTTP.
func probeServer(ctx context.Context, port int) (string, error) {
	client := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
	var lastErr error
	for _, scheme := range []string{"https", "http"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s://127.0.0.1:%d/api/localsend/v2/info", scheme, port), nil)
		if err != nil {
			return "", err
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("status %d", resp.StatusCode)
			continue
		}
		var info struct {
			Alias string `json:"alias"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
			return "", err
		}
		if info.Alias == "" {
			info.Alias = "LocalGo"
		}
		return info.Alias, nil
	}
	return "", lastErr
}

func checkMulticast(ctx context.Context, cfg *config.Config, port int) CheckResult {
	r := CheckResult{Name: "Multicast discovery"}
	addr, err := net.ResolveUDPAddr("udp4", fmt.Sprintf("%s:%d", cfg.MulticastGroup, port))
	if err != nil {
		r.Status = StatusFail
		r.Summary = fmt.Sprintf("invalid multicast address: %v", err)
		return r
	}
	conn, err := net.ListenMulticastUDP("udp4", nil, addr)
	if err != nil {
		r.Status = StatusWarn
		r.Summary = fmt.Sprintf("cannot join %s: %v", addr, err)
		if runtime.GOOS == "android" {
			r.Hint = "Android/Termux often blocks multicast; use scan --range or send --ip"
		} else {
			r.Hint = "check your firewall and that the interface supports multicast"
		}
		return r
	}
	conn.Close()
	r.Status = StatusOK
	r.Summary = fmt.Sprintf("joined multicast group %s", addr)
	_ = ctx
	return r
}

func checkDownloadDir(cfg *config.Config) CheckResult {
	r := CheckResult{Name: "Download directory"}
	if err := os.MkdirAll(cfg.DownloadDir, 0755); err != nil {
		r.Status = StatusFail
		r.Summary = fmt.Sprintf("cannot create %s: %v", cfg.DownloadDir, err)
		return r
	}
	probe := filepath.Join(cfg.DownloadDir, ".doctor-write-test")
	if err := os.WriteFile(probe, []byte("x"), 0644); err != nil {
		r.Status = StatusFail
		r.Summary = fmt.Sprintf("%s is not writable: %v", cfg.DownloadDir, err)
		return r
	}
	os.Remove(probe)

	free, err := storage.CheckFreeSpace(cfg.DownloadDir)
	if err != nil {
		r.Status = StatusWarn
		r.Summary = fmt.Sprintf("%s writable, disk space unknown: %v", cfg.DownloadDir, err)
		return r
	}
	r.Status = StatusOK
	r.Summary = fmt.Sprintf("%s writable, %s free", cfg.DownloadDir, formatBytes(int64(free)))
	return r
}

func checkClipboard(cfg *config.Config) CheckResult {
	r := CheckResult{Name: "Clipboard backend"}
	if cfg.NoClipboard {
		r.Status = StatusOK
		r.Summary = "disabled (--no-clipboard)"
		return r
	}
	if clipboard.Available() {
		r.Status = StatusOK
		r.Summary = "read/write provider detected"
		return r
	}
	r.Status = StatusWarn
	r.Summary = "no clipboard provider found; text will be saved as files"
	r.Hint = clipboardHint()
	return r
}

func clipboardHint() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS includes pbcopy/pbpaste"
	case "windows":
		return "Windows includes clip / Get-Clipboard"
	case "linux":
		return "install wl-clipboard (Wayland) or xclip/xsel (X11)"
	default:
		return "install a clipboard tool for your platform"
	}
}

func checkNotifications(cfg *config.Config) CheckResult {
	r := CheckResult{Name: "Notifications"}
	if cfg.NotificationCmd != "" {
		r.Status = StatusOK
		r.Summary = "custom notification command configured"
		return r
	}
	candidates := []string{}
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{"osascript"}
	case "windows":
		candidates = []string{"powershell"}
	case "android":
		candidates = []string{"termux-notification"}
	default:
		candidates = []string{"notify-send"}
	}
	for _, bin := range candidates {
		if _, err := exec.LookPath(bin); err == nil {
			r.Status = StatusOK
			r.Summary = fmt.Sprintf("using %s", bin)
			return r
		}
	}
	r.Status = StatusWarn
	r.Summary = fmt.Sprintf("no notifier found (looked for %v)", candidates)
	r.Hint = "notifications will fall back to logs"
	return r
}

func checkDaemon(ctx context.Context) CheckResult {
	r := CheckResult{Name: "Daemon / IPC socket"}
	sock := ipc.SocketPath()
	if _, err := os.Stat(sock); err != nil {
		r.Status = StatusOK
		r.Summary = "no daemon running (nothing to check)"
		return r
	}
	st, err := ipc.NewClient(sock).Status(ctx)
	if err != nil {
		r.Status = StatusWarn
		r.Summary = fmt.Sprintf("socket exists at %s but is not responding: %v", sock, err)
		return r
	}
	r.Status = StatusOK
	r.Summary = fmt.Sprintf("daemon reachable: %s on port %d", st.Alias, st.Port)
	return r
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
