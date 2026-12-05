package doctor

import (
	"context"
	"net"
	"testing"

	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/crypto"
	"github.com/bethropolis/localgo/pkg/logging"
)

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	sec, err := crypto.GenerateSecurityContext("doctor-test", logging.NewQuiet())
	if err != nil {
		t.Fatal(err)
	}
	return &config.Config{
		Alias:           "doctor-test",
		Port:            53317,
		HttpsEnabled:    true,
		SecurityContext: sec,
		DownloadDir:     t.TempDir(),
	}
}

func TestRun_ReturnsAllChecks(t *testing.T) {
	cfg := testConfig(t)
	results := Run(context.Background(), cfg, Options{Port: 0})
	if len(results) != 8 {
		t.Fatalf("got %d checks, want 8", len(results))
	}
	for _, r := range results {
		switch r.Status {
		case StatusOK, StatusWarn, StatusFail:
		default:
			t.Errorf("check %q has invalid status %q", r.Name, r.Status)
		}
		if r.Name == "" {
			t.Error("check with empty name")
		}
	}
}

func TestCheckConfig_WithGeneratedCert(t *testing.T) {
	cfg := testConfig(t)
	r := checkConfig(cfg)
	if r.Status != StatusOK {
		t.Errorf("status = %s (%s), want ok", r.Status, r.Summary)
	}
}

func TestCheckConfig_MissingContext(t *testing.T) {
	if r := checkConfig(&config.Config{}); r.Status != StatusFail {
		t.Errorf("status = %s, want fail", r.Status)
	}
}

func TestCheckDownloadDir(t *testing.T) {
	cfg := testConfig(t)
	if r := checkDownloadDir(cfg); r.Status != StatusOK {
		t.Errorf("status = %s (%s), want ok", r.Status, r.Summary)
	}
}

func TestCheckPort_Free(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	if r := checkPort(context.Background(), port); r.Status != StatusOK {
		t.Errorf("status = %s (%s), want ok", r.Status, r.Summary)
	}
}

func TestHasFailure(t *testing.T) {
	if HasFailure([]CheckResult{{Status: StatusWarn}}) {
		t.Error("warn should not count as failure")
	}
	if !HasFailure([]CheckResult{{Status: StatusOK}, {Status: StatusFail}}) {
		t.Error("fail should be detected")
	}
}
