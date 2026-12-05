package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/bethropolis/localgo/pkg/events"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/server/handlers"
)

// ErrNoServer is returned when nothing is listening on the socket path.
var ErrNoServer = errors.New("no running LocalGo IPC server")

// Client talks HTTP over the Unix control socket.
type Client struct {
	sockPath string
	http     *http.Client
}

// NewClient creates a client for the given socket path (empty = default).
func NewClient(sockPath string) *Client {
	if sockPath == "" {
		sockPath = SocketPath()
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sockPath)
		},
	}
	return &Client{sockPath: sockPath, http: &http.Client{Transport: transport}}
}

// SocketPath returns the socket path the client is bound to.
func (c *Client) SocketPath() string { return c.sockPath }

// CheckSocket verifies a socket is present, returning an actionable error.
func (c *Client) CheckSocket() error {
	if _, err := os.Stat(c.sockPath); err != nil {
		return fmt.Errorf("%w at %s (start one with 'localgo serve --ipc')", ErrNoServer, c.sockPath)
	}
	return nil
}

func (c *Client) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix"+path, nil)
	if err != nil {
		return nil, err
	}
	return c.http.Do(req)
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	resp, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", path, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Status fetches the running daemon's status.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var s Status
	err := c.getJSON(ctx, "/v1/status", &s)
	return s, err
}

// Devices lists the daemon's discovered peers.
func (c *Client) Devices(ctx context.Context) ([]*model.Device, error) {
	var d []*model.Device
	err := c.getJSON(ctx, "/v1/devices", &d)
	return d, err
}

// Pending lists transfers awaiting a decision.
func (c *Client) Pending(ctx context.Context) ([]handlers.PendingTransfer, error) {
	var p []handlers.PendingTransfer
	err := c.getJSON(ctx, "/v1/pending", &p)
	return p, err
}

// Decide accepts or rejects a pending transfer.
func (c *Client) Decide(ctx context.Context, pendingID string, accept bool) error {
	action := "reject"
	if accept {
		action = "accept"
	}
	resp, err := c.get(ctx, "/v1/transfer/"+action+"?pendingId="+pendingID)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("decision failed: %s", resp.Status)
	}
	return nil
}

// StreamEvents subscribes to the SSE event stream, calling onEvent for each
// event until ctx is cancelled or onEvent returns an error. A non-zero
// lastEventID resumes from that point.
func (c *Client) StreamEvents(ctx context.Context, lastEventID uint64, onEvent func(events.Event) error) error {
	return c.streamEvents(ctx, lastEventID, lastEventID > 0, onEvent)
}

// streamEvents is the shared implementation; resume also replays from ID 0.
func (c *Client) streamEvents(ctx context.Context, lastEventID uint64, resume bool, onEvent func(events.Event) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/v1/events", nil)
	if err != nil {
		return err
	}
	if resume {
		req.Header.Set("Last-Event-ID", strconv.FormatUint(lastEventID, 10))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("events: %s", resp.Status)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	var data strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "data:"):
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		case line == "":
			if data.Len() == 0 {
				continue
			}
			var evt events.Event
			if err := json.Unmarshal([]byte(data.String()), &evt); err != nil {
				return fmt.Errorf("decode event: %w", err)
			}
			data.Reset()
			if err := onEvent(evt); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}
