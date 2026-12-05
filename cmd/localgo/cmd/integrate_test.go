package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShellQuote(t *testing.T) {
	tests := map[string]string{
		"/usr/local/bin/localgo": `'/usr/local/bin/localgo'`,
		"/tmp/it's here":         `'/tmp/it'\''s here'`,
	}
	for in, want := range tests {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInstallAndUninstallIntegration(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sub", "localgo-send.desktop")
	files := []IntegrationFile{{Path: path, Content: "Exec=localgo send %F\n", Mode: 0644}}

	integrateDryRun = true
	if err := installIntegration(files); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("dry-run must not write files")
	}

	integrateDryRun = false
	if err := installIntegration(files); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "localgo send") {
		t.Fatalf("installed file wrong: %q, %v", data, err)
	}

	if err := uninstallIntegration(files); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("expected the file to be removed")
	}
}
