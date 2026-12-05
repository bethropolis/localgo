package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/bethropolis/localgo/pkg/events"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/server/handlers"
)

func TestClient_NoServer(t *testing.T) {
	dir, err := os.MkdirTemp("", "lgipc")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)

	c := NewClient(filepath.Join(dir, "missing.sock"))
	err = c.CheckSocket()
	if !errors.Is(err, ErrNoServer) {
		t.Fatalf("expected ErrNoServer, got %v", err)
	}
}

func TestClient_RoundTrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("IPC socket is unsupported on Windows")
	}

	broker := events.NewBroker()
	reg := handlers.NewPendingRegistry(broker)
	ctrl := fakeController{
		status:  Status{Alias: "daemon", Port: 53317, PendingCount: 0},
		devices: []*model.Device{{Alias: "peer", IP: "10.0.0.5"}},
		pending: reg,
	}
	ipcSrv, _ := startTestIPC(t, ctrl, broker)
	defer ipcSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := NewClient(ipcSrv.SocketPath())

	status, err := c.Status(ctx)
	if err != nil || status.Alias != "daemon" {
		t.Fatalf("Status = %+v, %v", status, err)
	}
	devices, err := c.Devices(ctx)
	if err != nil || len(devices) != 1 || devices[0].Alias != "peer" {
		t.Fatalf("Devices = %+v, %v", devices, err)
	}

	// Publish before streaming; resume from 0 replays the retained event.
	broker.Publish(events.TypeDeviceDiscovered, map[string]any{"alias": "replayed"})
	got := make(chan events.Event, 4)
	streamCtx, stop := context.WithCancel(ctx)
	go func() {
		_ = c.streamEvents(streamCtx, 0, true, func(e events.Event) error {
			got <- e
			return nil
		})
	}()
	select {
	case e := <-got:
		if e.Type != events.TypeDeviceDiscovered {
			t.Errorf("event type = %q", e.Type)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("did not receive a replayed event")
	}

	broker.Publish(events.TypeTransferProgress, map[string]any{"file": "a"})
	select {
	case e := <-got:
		if e.Type != events.TypeTransferProgress {
			t.Errorf("event type = %q", e.Type)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("did not receive a live event")
	}
	stop()
}

func TestClient_Decide(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("IPC socket is unsupported on Windows")
	}
	broker := events.NewBroker()
	reg := handlers.NewPendingRegistry(broker)
	ipcSrv, _ := startTestIPC(t, fakeController{pending: reg}, broker)
	defer ipcSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := NewClient(ipcSrv.SocketPath())

	if err := c.Decide(ctx, "does-not-exist", true); err == nil {
		t.Fatal("expected an error for an unknown pending ID")
	}
	_ = json.Marshal // keep encoding/json imported for future request bodies
}
