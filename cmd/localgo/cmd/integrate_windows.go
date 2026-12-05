//go:build windows

package cmd

import (
	"os"
	"path/filepath"
)

// platformIntegrationFiles registers a "Send with LocalGo" SendTo entry.
func platformIntegrationFiles(exe string) []IntegrationFile {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return nil
	}
	path := filepath.Join(appData, "Microsoft", "Windows", "SendTo", "Send with LocalGo.cmd")
	content := "@echo off\r\n\"" + exe + "\" send %*\r\nif errorlevel 1 pause\r\n"
	return []IntegrationFile{{Path: path, Content: content, Mode: 0644}}
}
