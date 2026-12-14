// Package server provides HTTP server functionality for LocalGo
package server

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/events"
	"github.com/bethropolis/localgo/pkg/history"
	"github.com/bethropolis/localgo/pkg/httputil"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/server/handlers"
	"github.com/bethropolis/localgo/pkg/server/services"
)

// Server manages the HTTP/S server lifecycle.
type Server struct {
	config          *config.Config
	httpServer      *http.Server
	router          *http.ServeMux
	receiveService  *services.ReceiveService
	sendService     *services.SendService
	registryService *services.RegistryService
	nonceService    *services.NonceService
	logger          *logging.Logger
	historyLog      *history.Logger // closed in Shutdown()
	shutdownCtx     context.Context
	shutdownCancel  context.CancelFunc
	// runCtx is cancelled to ask Start to shut down (e.g. share --once after
	// the first download) without racing on httpServer.
	runCtx    context.Context
	runCancel context.CancelFunc
	// transferHook, when set before Start, routes transfer accept/reject
	// decisions to an external controller (pkg/ipc) instead of the
	// interactive terminal prompt.
	transferHook    bool
	pendingRegistry *handlers.PendingRegistry
	// eventBroker, when set, receives transfer activity for IPC/SSE streaming.
	eventBroker *events.Broker
}

// SetEventBroker enables streaming of transfer activity to IPC/SSE consumers.
func (s *Server) SetEventBroker(broker *events.Broker) {
	s.eventBroker = broker
}

// SetTransferHookEnabled routes transfer decisions to an external
// controller instead of the interactive prompt. Must be called before Start.
// The registry is available via PendingRegistry once the server is ready.
func (s *Server) SetTransferHookEnabled(enabled bool) {
	s.transferHook = enabled
}

// PendingRegistry returns the transfer-decision registry, or nil unless the
// transfer hook was enabled before Start.
func (s *Server) PendingRegistry() *handlers.PendingRegistry {
	return s.pendingRegistry
}

// RequestShutdown asks a running Start loop to shut down. Safe to call from
// HTTP handlers (e.g. share --once after the first download).
func (s *Server) RequestShutdown() {
	if s.runCancel != nil {
		s.runCancel()
	}
}

// NewServer creates a new Server instance.
func NewServer(cfg *config.Config, logger *logging.Logger) *Server {
	httputil.SetLogger(logger)
	router := http.NewServeMux()
	receiveService := services.NewReceiveService()
	sendService := services.NewSendService()
	registryService := services.NewRegistryService()
	nonceService := services.NewNonceService()
	shutdownCtx, shutdownCancel := context.WithCancel(context.Background())
	runCtx, runCancel := context.WithCancel(context.Background())
	return &Server{
		config:          cfg,
		router:          router,
		receiveService:  receiveService,
		sendService:     sendService,
		registryService: registryService,
		nonceService:    nonceService,
		logger:          logger,
		shutdownCtx:     shutdownCtx,
		shutdownCancel:  shutdownCancel,
		runCtx:          runCtx,
		runCancel:       runCancel,
	}
}

// securityMiddleware adds security headers, validates CORS origins, and
// optionally restricts clients to a set of allowed subnets.
func securityMiddleware(next http.Handler, allowed []*net.IPNet) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-XSS-Protection", "1; mode=block")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'")
		w.Header().Set("Referrer-Policy", "no-referrer")

		// Block cross-origin requests from external websites.
		// Native LocalSend clients never send an Origin header.
		if origin := r.Header.Get("Origin"); origin != "" && !isAllowedOrigin(origin, r.Host) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		if len(allowed) > 0 && !ipAllowed(httputil.RemoteIP(r), allowed) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// parseAllowedSubnets parses CIDR strings once at startup. An invalid entry is
// a configuration error, not something to silently ignore.
func parseAllowedSubnets(cidrs []string) ([]*net.IPNet, error) {
	var nets []*net.IPNet
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		_, network, err := net.ParseCIDR(c)
		if err != nil {
			return nil, fmt.Errorf("invalid allowed subnet %q: %w", c, err)
		}
		nets = append(nets, network)
	}
	return nets, nil
}

// ipAllowed reports whether ip is in one of the allowed networks. Loopback is
// always allowed so local health checks keep working.
func ipAllowed(ip net.IP, allowed []*net.IPNet) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() {
		return true
	}
	for _, network := range allowed {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// withBodyLimit caps request bodies when a positive limit is configured.
func withBodyLimit(h http.Handler, limit int64) http.Handler {
	if limit <= 0 {
		return h
	}
	return http.MaxBytesHandler(h, limit)
}

// isAllowedOrigin reports whether a browser Origin header may reach the
// server. The Origin's host must exactly match the request host or be a
// loopback host; prefix matching is deliberately avoided so origins like
// "http://localhost.evil.com" are rejected.
func isAllowedOrigin(origin, requestHost string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if strings.EqualFold(u.Host, requestHost) {
		return true
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// configureRoutes sets up the API routes.
func (s *Server) configureRoutes() {
	// Discovery Handlers (Phase 1)
	discoveryHandler := handlers.NewDiscoveryHandler(s.config, s.registryService, s.sendService, s.logger)
	s.router.HandleFunc("GET /api/localsend/v1/info", discoveryHandler.InfoHandler)
	s.router.HandleFunc("GET /api/localsend/v2/info", discoveryHandler.InfoHandler)
	s.router.HandleFunc("POST /api/localsend/v1/register", discoveryHandler.RegisterHandler)
	s.router.HandleFunc("POST /api/localsend/v2/register", discoveryHandler.RegisterHandler)

	// Receive Handlers (Phase 2)
	path := s.config.HistoryFile
	if path == "" {
		path = history.DefaultPath()
	}
	if path != history.DisabledSentinel {
		hl, err := history.NewLogger(path)
		if err != nil {
			s.logger.Warnf("Failed to initialize history logger at %s: %v", path, err)
		} else {
			s.historyLog = hl
			s.logger.Infof("Transfer history will be written to %s", path)
		}
	}

	receiveHandler := handlers.NewReceiveHandler(s.config, s.receiveService, s.historyLog, s.shutdownCtx, s.logger)
	receiveHandler.SetEventBroker(s.eventBroker)
	if s.transferHook {
		s.pendingRegistry = receiveHandler.EnableTransferHook()
	}
	s.router.HandleFunc("POST /api/localsend/v1/prepare-upload", receiveHandler.PrepareUploadHandlerV1)
	s.router.HandleFunc("POST /api/localsend/v2/prepare-upload", receiveHandler.PrepareUploadHandlerV2)
	s.router.HandleFunc("POST /api/localsend/v3/prepare-upload", receiveHandler.PrepareUploadHandlerV2)
	s.router.HandleFunc("POST /api/localsend/v2/upload", receiveHandler.UploadHandlerV2)
	s.router.HandleFunc("POST /api/localsend/v3/upload", receiveHandler.UploadHandlerV2)
	s.router.HandleFunc("POST /api/localsend/v2/cancel", receiveHandler.CancelHandler)
	s.router.HandleFunc("POST /api/localsend/v3/cancel", receiveHandler.CancelHandler)

	// Protocol v3 discovery (nonce exchange + register). Transfer endpoints
	// above are aliased to the v2 handlers: the v3 DTOs differ only in the
	// info block (token/hasWebInterface), which the handlers already accept.
	v3Handler := handlers.NewV3Handler(s.config, s.registryService, s.sendService, s.nonceService, s.logger)
	s.router.HandleFunc("POST /api/localsend/v3/nonce", v3Handler.NonceHandler)
	s.router.HandleFunc("POST /api/localsend/v3/register", v3Handler.RegisterHandler)

	// Download Handlers
	downloadHandler := handlers.NewDownloadHandler(s.config, s.sendService, s.logger)
	downloadHandler.SetShutdownFn(s.RequestShutdown)
	maxDownloads := s.config.MaxDownloads
	if maxDownloads == 0 && s.config.ShareOnce {
		maxDownloads = 1
	}
	downloadHandler.SetBounds(maxDownloads, s.config.ShareRateLimit)
	s.router.HandleFunc("POST /api/localsend/v2/prepare-download", downloadHandler.PrepareDownloadHandler)
	s.router.HandleFunc("GET /api/localsend/v2/download", downloadHandler.DownloadHandler)

	// Root web landing page for browser access (fixes 404 on http://IP:PORT)
	s.router.HandleFunc("GET /", downloadHandler.WebShareHandler)

	if s.config.WebUpload {
		webHandler := handlers.NewWebUploadHandler(s.config, receiveHandler, s.logger)
		s.router.HandleFunc("GET /drop", webHandler.PageHandler)
		s.router.HandleFunc("POST /api/localgo/web-upload", webHandler.UploadHandler)
		s.router.HandleFunc("POST /api/localgo/web-text", webHandler.TextHandler)
	}

	s.logger.Info("Configured API routes.")
}

// Start runs the HTTP/S server.
func (s *Server) Start(ctx context.Context, readyChan chan<- struct{}) error {
	s.configureRoutes()

	allowedNets, err := parseAllowedSubnets(s.config.AllowedSubnets)
	if err != nil {
		return err
	}

	bindHost := "0.0.0.0"
	if s.config.BindAddress != "" {
		bindHost = s.config.BindAddress
	}

	addr := fmt.Sprintf("%s:%d", bindHost, s.config.Port)
	s.httpServer = &http.Server{
		Addr:              addr,
		Handler:           withBodyLimit(securityMiddleware(s.router, allowedNets), s.config.MaxBodySize),
		ReadTimeout:       0, // body timeout handled by MaxBytesReader / LimitReader
		WriteTimeout:      300 * time.Second,
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return s.shutdownCtx },
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Port occupied – retry with port 0 (OS assigns free port)
		s.logger.Warnf("Port %d is busy, binding to a free port", s.config.Port)
		cli.Notify("LocalGo: Port Changed",
			fmt.Sprintf("Port %d was busy. Now running on a different port.", s.config.Port))

		addr = fmt.Sprintf("%s:0", bindHost)
		ln, err = net.Listen("tcp", addr)
		if err != nil {
			return fmt.Errorf("failed to bind port: %w", err)
		}

		actualPort := ln.Addr().(*net.TCPAddr).Port
		s.config.Port = actualPort
		addr = fmt.Sprintf("%s:%d", bindHost, actualPort)
		s.httpServer.Addr = addr
		s.logger.Infof("Server bound to port %d", actualPort)
	}

	serverErrChan := make(chan error, 1)
	// Capture the server locally: Shutdown clears s.httpServer, and the Serve
	// goroutine must not read the field concurrently.
	httpServer := s.httpServer

	if s.config.HttpsEnabled {
		s.logger.Infof("Starting HTTPS server on %s with alias %s", addr, s.config.Alias)
		var cert tls.Certificate
		var err error
		if s.config.CustomTLSCertPath != "" && s.config.CustomTLSKeyPath != "" {
			cert, err = tls.LoadX509KeyPair(s.config.CustomTLSCertPath, s.config.CustomTLSKeyPath)
			if err == nil && len(cert.Certificate) > 0 {
				if leaf, parseErr := x509.ParseCertificate(cert.Certificate[0]); parseErr == nil {
					hash := sha256.Sum256(leaf.Raw)
					s.config.SetCustomFingerprint(hex.EncodeToString(hash[:]))
					s.logger.Infof("Using custom TLS certificate, fingerprint: %.16s...", hex.EncodeToString(hash[:]))
				}
			}
		} else {
			cert, err = tls.X509KeyPair([]byte(s.config.SecurityContext.Certificate), []byte(s.config.SecurityContext.PrivateKey))
		}
		if err != nil {
			return fmt.Errorf("failed to load TLS key pair: %w", err)
		}
		s.httpServer.TLSConfig = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}

		tlsListener := tls.NewListener(ln, s.httpServer.TLSConfig)

		go func() {
			if err := httpServer.Serve(tlsListener); err != nil && err != http.ErrServerClosed {
				serverErrChan <- err
			}
		}()
	} else {
		s.logger.Infof("Starting HTTP server on %s with alias %s", addr, s.config.Alias)
		go func() {
			if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
				serverErrChan <- err
			}
		}()
	}

	// Signal that the port is successfully bound
	if readyChan != nil {
		readyChan <- struct{}{}
	}

	// Wait for context cancellation, an explicit shutdown request, or server error
	select {
	case err := <-serverErrChan:
		return fmt.Errorf("server failed to start: %w", err)
	case <-ctx.Done():
	case <-s.runCtx.Done():
	}
	s.logger.Info("Server shutting down...")
	return s.Shutdown(context.Background())
}

// Shutdown gracefully shuts down the server.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpServer == nil {
		return nil
	}

	// Cancel the shutdown context so in-flight handlers can abort early
	if s.shutdownCancel != nil {
		s.shutdownCancel()
	}

	// Close all active receive sessions to stop progress bars and clean up
	if s.receiveService != nil {
		s.receiveService.CloseAllSessions()
	}

	shutdownCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := s.httpServer.Shutdown(shutdownCtx); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			s.logger.Warn("Server shutdown timed out — some in-flight requests interrupted")
		} else {
			return fmt.Errorf("server shutdown failed: %w", err)
		}
	}
	s.logger.Info("Server stopped.")
	s.httpServer = nil
	if s.receiveService != nil {
		s.receiveService.Close()
	}
	if s.historyLog != nil {
		if err := s.historyLog.Close(); err != nil {
			s.logger.Warnf("Failed to close history log: %v", err)
		}
		s.historyLog = nil
	}
	return nil
}

// GetSendService returns the SendService instance.
func (s *Server) GetSendService() *services.SendService {
	return s.sendService
}
