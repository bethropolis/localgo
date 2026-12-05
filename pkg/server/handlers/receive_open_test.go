package handlers

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/bethropolis/localgo/pkg/config"
)

func TestOpenDownloadDir_RunsOpener(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses a fake xdg-open")
	}

	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "opened")
	script := "#!/bin/sh\necho \"$1\" > " + marker + "\n"
	if err := os.WriteFile(filepath.Join(binDir, "xdg-open"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	h := &ReceiveHandler{
		config: &config.Config{OpenDir: true, DownloadDir: root},
		logger: testLogger,
	}
	h.openDownloadDir()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("xdg-open was not executed")
}
