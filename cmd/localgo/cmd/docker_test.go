package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/spf13/cobra"
)

func TestChownRecursive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chown semantics differ on Windows")
	}

	root := t.TempDir()
	sub := filepath.Join(root, "nested")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "file"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := chownRecursive(root, os.Getuid(), os.Getgid()); err != nil {
		t.Fatalf("chownRecursive: %v", err)
	}
}

func TestPersistentPreRunE_SkipsDockerStart(t *testing.T) {
	oldVersion := versionFlag
	versionFlag = false
	defer func() { versionFlag = oldVersion }()

	if err := rootCmd.PersistentPreRunE(&cobra.Command{Use: "docker-start"}, nil); err != nil {
		t.Fatalf("docker-start should skip config loading, got: %v", err)
	}
}
