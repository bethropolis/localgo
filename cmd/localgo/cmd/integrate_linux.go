//go:build linux && !android

package cmd

import (
	"os"
	"path/filepath"
)

// platformIntegrationFiles returns Linux file-manager integration files.
func platformIntegrationFiles(exe string) []IntegrationFile {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	var files []IntegrationFile

	// KDE Dolphin service menu.
	files = append(files, IntegrationFile{
		Path: filepath.Join(home, ".local/share/kio/servicemenus/localgo-send.desktop"),
		Mode: 0644,
		Content: `[Desktop Entry]
Type=Service
ServiceTypes=KonqPopupMenu/Plugin
MimeType=all/all;
Actions=SendWithLocalGo;
X-KDE-Priority=TopLevel

[Desktop Action SendWithLocalGo]
Name=Send with LocalGo
Icon=network-transmit-receive
Exec=localgo-send-terminal %F
`,
	})

	// GNOME Nautilus script.
	files = append(files, IntegrationFile{
		Path: filepath.Join(home, ".local/share/nautilus/scripts/Send with LocalGo"),
		Mode: 0755,
		Content: `#!/bin/sh
# Launch a terminal so LocalGo can show its device picker.
for f in "$@"; do
    set -- "$@"
done
if command -v x-terminal-emulator >/dev/null 2>&1; then
    exec x-terminal-emulator -e ` + shellQuote(exe) + ` send "$@"
elif command -v xterm >/dev/null 2>&1; then
    exec xterm -e ` + shellQuote(exe) + ` send "$@"
else
    ` + shellQuote(exe) + ` send "$@"
fi
`,
	})

	// Generic XDG desktop action.
	files = append(files, IntegrationFile{
		Path: filepath.Join(home, ".local/share/applications/localgo-send.desktop"),
		Mode: 0644,
		Content: `[Desktop Entry]
Type=Application
Name=Send with LocalGo
Exec=` + exe + ` send %F
MimeType=application/octet-stream;
Terminal=true
NoDisplay=true
`,
	})

	return files
}
