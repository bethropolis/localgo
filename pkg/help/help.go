package help

import (
	"fmt"
	"strings"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/charmbracelet/lipgloss"
)

// CommandHelp represents help information for a command
type CommandHelp struct {
	Name        string
	Description string
	Usage       string
	Examples    []string
	Flags       []FlagHelp
}

// FlagHelp represents help information for a flag
type FlagHelp struct {
	Name        string
	Type        string
	Default     string
	Description string
}

// ShowMainUsage displays the main help screen with colored output
func ShowMainUsage() {
	header := cli.HeaderStyle.Render("LocalGo CLI")
	subheader := cli.InfoStyle.Render("LocalSend v2.2 Protocol Implementation")

	fmt.Printf("%s - %s\n\n", header, subheader)

	fmt.Printf("%s\n", cli.WarningStyle.Render("USAGE:"))
	fmt.Printf("    localgo <COMMAND> [OPTIONS]\n\n")

	fmt.Printf("%s\n", cli.WarningStyle.Render("COMMANDS:"))
	commands := []struct {
		name, desc string
	}{
		{"serve", "Start the LocalGo server to receive files"},
		{"share", "Share files so other devices can download them"},
		{"send", "Send a file or clipboard text to another device"},
		{"pull", "Download shared files from another device"},
		{"discover", "Discover devices using multicast"},
		{"scan", "Scan network for devices using HTTP"},
		{"devices", "List recently discovered devices"},
		{"drop", "Start a browser dropzone to receive files"},
		{"history", "Show file transfer history log"},
		{"stop", "Stop the running LocalGo daemon"},
		{"ctl", "Control a running daemon over its IPC socket"},
		{"trust", "Manage trusted device fingerprints"},
		{"doctor", "Diagnose configuration, network, and integration issues"},
		{"integrate", "Install file-manager integration"},
		{"config", "Manage LocalGo configuration (get/set/add/remove/open/unset/list/path)"},
		{"info", "Show device information"},
		{"completion", "Generate shell completion scripts"},
		{"help", "Show help information"},
		{"version", "Show version information"},
	}

	maxCmdWidth := 0
	for _, cmd := range commands {
		if w := lipgloss.Width(cmd.name); w > maxCmdWidth {
			maxCmdWidth = w
		}
	}
	cmdPad := maxCmdWidth + 2

	for _, cmd := range commands {
		styledName := cli.SuccessStyle.Render(cmd.name)
		padding := cmdPad - lipgloss.Width(cmd.name)
		fmt.Printf("    %s%s%s\n", styledName, strings.Repeat(" ", padding), cmd.desc)
	}

	fmt.Printf("\n%s\n", cli.WarningStyle.Render("OPTIONS:"))
	options := []struct{ flag, desc string }{
		{"-h, --help", "Show help"},
		{"-v, --version", "Show version"},
		{"--verbose", "Enable debug logging"},
		{"--json", "Enable JSON log output"},
		{"--no-color", "Disable colored output"},
		{"--private, -p", "Hide device identity during discovery/transfer"},
		{"--config", "Config file path"},
	}

	maxOptWidth := 0
	for _, opt := range options {
		if w := lipgloss.Width(opt.flag); w > maxOptWidth {
			maxOptWidth = w
		}
	}
	optPad := maxOptWidth + 2

	for _, opt := range options {
		styledFlag := cli.InfoStyle.Render(opt.flag)
		padding := optPad - lipgloss.Width(opt.flag)
		fmt.Printf("    %s%s%s\n", styledFlag, strings.Repeat(" ", padding), opt.desc)
	}
	fmt.Println()

	fmt.Printf("%s\n", cli.WarningStyle.Render("EXAMPLES:"))
	examples := []string{
		"localgo serve --port 8080 --http",
		"localgo discover --timeout 10",
		"localgo send --file document.pdf --to MyPhone",
		"localgo send --clipboard --to MyPhone",
		"localgo send --stdin < document.txt --to MyPhone",
		"localgo send --file large.zip --quick",
		"localgo send --ip 192.168.1.42:53317 --file photo.jpg",
		"localgo send --file secret.pdf --to MyPhone --pin 1234",
		"localgo share --file document.pdf",
		"localgo share --file photo.jpg --once",
		"localgo pull --from MyPhone",
		"localgo drop --pin 1234",
		"localgo ctl status",
		"localgo trust add MyPhone",
		"localgo doctor",
		"localgo integrate install",
		"localgo history --limit 20",
		"localgo scan --range 192.168.1.0/24",
		"localgo config set alias MyDevice",
		"localgo config add static_peers 10.0.0.5:53317",
		"localgo config remove static_peers 10.0.0.5:53317",
		"localgo config open",
		"localgo config unset port",
		"localgo config list",
		"localgo help send",
	}

	for _, ex := range examples {
		fmt.Printf("    %s\n", cli.SuccessStyle.Render(ex))
	}

	fmt.Printf("\n%s\n", cli.HeaderStyle.Render("For more information about a specific command, use:"))
	fmt.Printf("    localgo help <COMMAND>\n\n")

	fmt.Printf("%s\n", cli.WarningStyle.Render("ENVIRONMENT VARIABLES:"))
	envVars := []struct {
		name, desc string
	}{
		{"LOCALSEND_ALIAS", "Device alias"},
		{"LOCALSEND_PORT", "Default port"},
		{"LOCALSEND_DOWNLOAD_DIR", "Download directory"},
		{"LOCALSEND_PIN", "Security PIN"},
		{"LOCALSEND_FORCE_HTTP", "Use HTTP instead of HTTPS"},
		{"LOCALSEND_DEVICE_TYPE", "Device type (mobile/desktop/server/laptop/tablet/headless/web/other)"},
		{"LOCALSEND_DEVICE_MODEL", "Device model string"},
		{"LOCALSEND_AUTO_ACCEPT", "Auto-accept incoming files (true/1)"},
		{"LOCALSEND_NO_CLIPBOARD", "Save incoming text as file instead of clipboard (true/1)"},
		{"LOCALSEND_QUIET", "Quiet mode - minimal output (true/1)"},
		{"LOCALSEND_HISTORY", "Path to transfer history JSONL file"},
		{"LOCALSEND_EXEC", "Shell command to execute after each received file"},
		{"LOCALSEND_MULTICAST_GROUP", "Multicast group address"},
		{"LOCALSEND_SECURITY_DIR", "Security directory path"},
		{"LOCALSEND_LOG_LEVEL", "Log verbosity (debug/info/warn/error)"},
		{"LOCALSEND_DISCOVERY_STRATEGY", "Discovery strategy: full (default) or fast"},
		{"LOCALSEND_FILE_CONFLICT_RESOLUTION", "File conflict: rename (default), overwrite, skip"},
		{"LOCALSEND_BIND_ADDRESS", "Bind to specific IP/interface"},
		{"LOCALSEND_STATIC_PEERS", "Comma-separated list of static peer IP:port"},
		{"LOCALSEND_TRUSTED_FINGERPRINTS", "Comma-separated list of trusted device fingerprints"},
		{"LOCALSEND_CONCURRENCY", "Max parallel upload workers (default: 4)"},
		{"LOCALSEND_SHELL", "Shell prefix for exec hooks (default: sh -c)"},
		{"LOCALSEND_CLIPBOARD_WRITE_CMD", "Custom clipboard write command"},
		{"LOCALSEND_CLIPBOARD_READ_CMD", "Custom clipboard read command"},
		{"LOCALSEND_TLS_CERT", "Custom TLS certificate path"},
		{"LOCALSEND_TLS_KEY", "Custom TLS private key path"},
		{"LOCALSEND_NOTIFICATION_CMD", "Custom notification command"},
		{"LOCALSEND_MAX_BODY_SIZE", "Max request body size in bytes (0 = unlimited)"},
		{"LOCALSEND_MAX_FILE_SIZE", "Max size per received file (e.g. 500MB; 0 = unlimited)"},
		{"LOCALSEND_MAX_TOTAL_SIZE", "Max total size per transfer session (0 = unlimited)"},
		{"LOCALSEND_ALLOWED_SUBNETS", "Comma-separated CIDRs allowed to reach the server (empty = all)"},
	}

	for _, env := range envVars {
		fmt.Printf("    %-28s %s\n", cli.InfoStyle.Render(env.name), env.desc)
	}
	fmt.Println()
}

// ShowCommandHelp displays help for a specific command
func ShowCommandHelp(help CommandHelp) {
	header := cli.HeaderStyle.Render("LocalGo CLI")

	fmt.Printf("%s - %s\n", header, help.Description)
	fmt.Printf("\n%s\n", cli.WarningStyle.Render("USAGE:"))
	fmt.Printf("    %s\n\n", help.Usage)

	if len(help.Examples) > 0 {
		fmt.Printf("%s\n", cli.WarningStyle.Render("EXAMPLES:"))
		for _, example := range help.Examples {
			fmt.Printf("    %s\n", cli.SuccessStyle.Render(example))
		}
		fmt.Println()
	}

	if len(help.Flags) > 0 {
		fmt.Printf("%s\n", cli.WarningStyle.Render("OPTIONS:"))
		for _, flag := range help.Flags {
			flagName := cli.InfoStyle.Render(flag.Name)
			defaultVal := ""
			if flag.Default != "" {
				defaultVal = fmt.Sprintf(" %s", cli.MutedStyle.Render(fmt.Sprintf("(default: %s)", flag.Default)))
			}
			fmt.Printf("    %-30s %s%s\n", flagName, flag.Description, defaultVal)
		}
		fmt.Println()
	}
}

// ShowVersion displays version information with colors
func ShowVersion(version, commit, date string) {
	fmt.Printf("%s %s\n",
		cli.HeaderStyle.Render("LocalGo CLI"),
		cli.SuccessStyle.Render(version))
	fmt.Printf("%s %s\n",
		cli.HighlightStyle.Render("Git Commit:"),
		commit)
	fmt.Printf("%s %s\n",
		cli.HighlightStyle.Render("Build Date:"),
		date)
	fmt.Printf("%s %s\n",
		cli.HighlightStyle.Render("Protocol:"),
		cli.SuccessStyle.Render("LocalSend v2.2"))
}
