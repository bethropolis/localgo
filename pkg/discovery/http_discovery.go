// File: pkg/discovery/http_discovery.go
package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/network"
)

type HTTPDiscoveryConfig struct {
	RequestTimeout time.Duration
}

// preProbeTimeout bounds the TCP pre-probe before a register request is sent.
// Wi-Fi peers on a busy access point routinely take 200-500 ms to accept a
// connection; a shorter probe hides them from the subnet scan entirely.
const preProbeTimeout = 1 * time.Second

func DefaultHTTPDiscoveryConfig() *HTTPDiscoveryConfig {
	return &HTTPDiscoveryConfig{
		// Peers answer slowly on Wi-Fi: a register is TCP + TLS + request, which
		// is over a second on a network with a few hundred milliseconds of RTT.
		RequestTimeout: 5 * time.Second,
	}
}

type HTTPDiscovery struct {
	config        *HTTPDiscoveryConfig
	dto           model.RegisterDto
	client        *http.Client
	deviceHandler func(*model.Device)
	logger        *logging.Logger
}

func NewHTTPDiscovery(config *HTTPDiscoveryConfig, dto model.RegisterDto, handler func(*model.Device), logger *logging.Logger) *HTTPDiscovery {
	if config == nil {
		config = DefaultHTTPDiscoveryConfig()
	}
	if logger == nil {
		logger = logging.NewQuiet()
	}

	client := &http.Client{
		Timeout: config.RequestTimeout,
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   preProbeTimeout,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSClientConfig:       clientTLSConfig(),
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   3 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}

	return &HTTPDiscovery{
		config:        config,
		dto:           dto,
		client:        client,
		deviceHandler: handler,
		logger:        logger,
	}
}

func (hd *HTTPDiscovery) FetchDeviceInfo(ctx context.Context, ip net.IP, port int) (*model.Device, error) {
	device, err := hd.RegisterWithDevice(ctx, ip, port, "https")
	if err != nil {
		device, err = hd.RegisterWithDevice(ctx, ip, port, "http")
	}
	return device, err
}

func (hd *HTTPDiscovery) RegisterWithDevice(ctx context.Context, ip net.IP, port int, scheme string) (*model.Device, error) {
	jsonData, err := json.Marshal(hd.dto)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}

	if scheme == "" {
		scheme = "http"
	}
	url := fmt.Sprintf("%s://%s/api/localsend/v2/register", scheme, net.JoinHostPort(ip.String(), strconv.Itoa(port)))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := hd.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	var infoDto model.InfoDto
	if err := json.Unmarshal(body, &infoDto); err != nil {
		return nil, fmt.Errorf("failed to parse response body: %w", err)
	}

	return &model.Device{
		IP:          ip.String(),
		Version:     infoDto.Version,
		Protocol:    model.ProtocolType(scheme),
		Port:        port,
		Alias:       infoDto.Alias,
		Fingerprint: infoDto.Fingerprint,
		DeviceModel: infoDto.DeviceModel,
		DeviceType:  infoDto.DeviceType,
		Download:    infoDto.Download,
		LastSeen:    time.Now(),
		Available:   true,
	}, nil
}

// tcpPreProbe performs a quick TCP dial to check if a host is reachable.
// TCPPreProbe quickly checks whether ip:port accepts a TCP connection.
func TCPPreProbe(ctx context.Context, ip net.IP, port int) bool {
	addr := net.JoinHostPort(ip.String(), strconv.Itoa(port))
	dialer := net.Dialer{Timeout: preProbeTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func (hd *HTTPDiscovery) ScanNetwork(ctx context.Context, ips []net.IP, port int) ([]*model.Device, error) {
	var devices []*model.Device
	var mu sync.Mutex
	var wg sync.WaitGroup
	deviceChan := make(chan *model.Device, len(ips))

	// Semaphore limits parallel pinging to prevent socket exhaustion
	sem := make(chan struct{}, 256)

	hd.logger.Debugf("Scanning %d IPs on port %d", len(ips), port)

	for _, ip := range ips {
		wg.Add(1)
		go func(ip net.IP) {
			defer wg.Done()

			sem <- struct{}{}
			defer func() { <-sem }()

			// TCP pre-probe: 150ms dial to quickly eliminate dead IPs
			if !TCPPreProbe(ctx, ip, port) {
				return
			}

			device, err := hd.RegisterWithDevice(ctx, ip, port, "https")
			if err != nil {
				device, err = hd.RegisterWithDevice(ctx, ip, port, "http")
				if err != nil {
					return
				}
			}

			deviceChan <- device
		}(ip)
	}

	wg.Wait()
	close(deviceChan)

	for device := range deviceChan {
		mu.Lock()
		devices = append(devices, device)
		mu.Unlock()
	}

	return devices, nil
}

func (hd *HTTPDiscovery) ScanLocalNetwork(ctx context.Context, port int) ([]*model.Device, error) {
	localIPs, err := getLocalNetworkIPs()
	if err != nil {
		return nil, fmt.Errorf("could not get local ip addresses to scan: %w", err)
	}
	localIPs = append(localIPs, net.ParseIP("127.0.0.1"))
	return hd.ScanNetwork(ctx, localIPs, port)
}

func getLocalNetworkIPs() ([]net.IP, error) {
	return network.GetLocalIPAddresses()
}
