//go:build android || (!linux && !darwin && !windows)

package cmd

import (
	"fmt"
	"os"
	"runtime"

	"github.com/bethropolis/localgo/pkg/cli"
)

// platformIntegrationFiles has no file-manager integration on this platform.
func platformIntegrationFiles(exe string) []IntegrationFile {
	if runtime.GOOS == "android" {
		cli.PrintInfo("On Termux you can wire localgo into the share menu:")
		fmt.Println("  mkdir -p ~/bin")
		fmt.Println(`  printf '#!/bin/sh\nexec localgo send "$@"\n' > ~/bin/termux-url-opener && chmod +x ~/bin/termux-url-opener`)
		fmt.Println("  (termux-file-editor works the same way for shared files)")
	}
	return nil
}

var _ = os.Getenv
