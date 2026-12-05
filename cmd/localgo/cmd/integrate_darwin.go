//go:build darwin

package cmd

import (
	"os"
	"path/filepath"
)

// platformIntegrationFiles returns a Finder Quick Action ("Send with LocalGo").
func platformIntegrationFiles(exe string) []IntegrationFile {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	bundle := filepath.Join(home, "Library/Services/Send with LocalGo.workflow/Contents")

	infoPlist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>NSServices</key>
  <array>
    <dict>
      <key>NSMenuItem</key>
      <dict><key>default</key><string>Send with LocalGo</string></dict>
      <key>NSMessage</key><string>runWorkflowAsService</string>
      <key>NSRequiredContext</key>
      <dict>
        <key>NSApplicationIdentifier</key>
        <string>com.apple.finder</string>
      </dict>
    </dict>
  </array>
</dict>
</plist>
`

	script := "/usr/bin/env " + shellQuote(exe) + ` send "$@"`

	documentWF := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>AMApplicationBuild</key><string>521</string>
  <key>AMApplicationVersion</key><string>2.10</string>
  <key>AMDocumentVersion</key><string>2</string>
  <key>actions</key>
  <array>
    <dict>
      <key>action</key>
      <dict>
        <key>ActionBundlePath</key>
        <string>/System/Library/Automator/Run Shell Script.action</string>
        <key>ActionName</key>
        <string>Run Shell Script</string>
        <key>ActionParameters</key>
        <dict>
          <key>COMMAND_STRING</key><string>` + script + `</string>
          <key>SHELL</key><string>/bin/sh</string>
          <key>inputMethod</key><integer>1</integer>
          <key>passAsArguments</key><true/>
        </dict>
      </dict>
    </dict>
  </array>
  <key>connectors</key>
  <dict/>
  <key>workflowMetaData</key>
  <dict>
    <key>serviceInputTypeIdentifier</key><string>com.apple.Automator.fileSystemObject</string>
    <key>serviceOutputTypeIdentifier</key><string>com.apple.Automator.nothing</string>
    <key>serviceProcessesInput</key><integer>1</integer>
  </dict>
</dict>
</plist>
`

	return []IntegrationFile{
		{Path: filepath.Join(bundle, "Info.plist"), Content: infoPlist, Mode: 0644},
		{Path: filepath.Join(bundle, "document.wflow"), Content: documentWF, Mode: 0644},
	}
}
