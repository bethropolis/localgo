package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/help"
	"github.com/spf13/cobra"
)

var (
	integrateDryRun bool
	integrateYes    bool
)

// IntegrationFile is one file an integration installs.
type IntegrationFile struct {
	Path    string
	Content string
	Mode    os.FileMode
}

// integrateFiles returns the platform integration files for this system.
func integrateFiles() ([]IntegrationFile, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("cannot determine binary path: %w", err)
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
		exe = resolved
	}
	return platformIntegrationFiles(exe), nil
}

func installIntegration(files []IntegrationFile) error {
	for _, f := range files {
		if integrateDryRun {
			cli.PrintInfo("would write %s", f.Path)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f.Path), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(f.Path, []byte(f.Content), f.Mode); err != nil {
			return err
		}
		cli.PrintSuccess("installed %s", f.Path)
	}
	return nil
}

func uninstallIntegration(files []IntegrationFile) error {
	for _, f := range files {
		if integrateDryRun {
			cli.PrintInfo("would remove %s", f.Path)
			continue
		}
		if err := os.Remove(f.Path); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		cli.PrintInfo("removed %s", f.Path)
	}
	return nil
}

var integrateCmd = &cobra.Command{
	Use:   "integrate",
	Short: "Install file-manager integration (right-click send)",
}

var integrateInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install the integration for detected file managers",
	RunE: func(cmd *cobra.Command, args []string) error {
		files, err := integrateFiles()
		if err != nil {
			return err
		}
		if len(files) == 0 {
			cli.PrintInfo("No supported file-manager integration for this platform.")
			return nil
		}
		if !integrateYes && !integrateDryRun {
			var ok bool
			if err := huhConfirm("Install LocalGo integration?", fmt.Sprintf("%d file(s)", len(files)), &ok); err != nil || !ok {
				return fmt.Errorf("aborted")
			}
		}
		return installIntegration(files)
	},
}

var integrateUninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Remove the integration files",
	RunE: func(cmd *cobra.Command, args []string) error {
		files, err := integrateFiles()
		if err != nil {
			return err
		}
		return uninstallIntegration(files)
	},
}

var integrateStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show which integration files are installed",
	RunE: func(cmd *cobra.Command, args []string) error {
		files, err := integrateFiles()
		if err != nil {
			return err
		}
		if len(files) == 0 {
			cli.PrintInfo("No supported file-manager integration for this platform.")
			return nil
		}
		for _, f := range files {
			state := "not installed"
			if _, err := os.Stat(f.Path); err == nil {
				state = "installed"
			}
			cli.PrintInfo("%-12s %s", state, f.Path)
		}
		return nil
	},
}

// shellQuote single-quotes a path for POSIX shells.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func init() {
	rootCmd.AddCommand(integrateCmd)
	integrateCmd.PersistentFlags().BoolVar(&integrateDryRun, "dry-run", false, "Show what would happen without changing files")
	integrateInstallCmd.Flags().BoolVar(&integrateYes, "yes", false, "Skip confirmation")
	integrateCmd.AddCommand(integrateInstallCmd, integrateUninstallCmd, integrateStatusCmd)

	integrateCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if h := help.GetCommandHelp("integrate"); h != nil {
			help.ShowCommandHelp(*h)
		}
	})
}
