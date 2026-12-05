package cmd

import (
	"context"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/config"
	"github.com/bethropolis/localgo/pkg/discovery"
	"github.com/bethropolis/localgo/pkg/help"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/send"
	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var (
	trustJSON bool
	trustYes  bool
)

var hexFingerprint = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// trustedList reads trusted_fingerprints from the current config source.
func trustedList() []string {
	if ViperCfg == nil {
		return nil
	}
	return ViperCfg.GetStringSlice("trusted_fingerprints")
}

// saveTrusted writes the list back to the config file.
func saveTrusted(list []string) error {
	if ViperCfg == nil {
		ViperCfg = config.LoadSource()
	}
	ViperCfg.Set("trusted_fingerprints", list)
	return ViperCfg.Save()
}

var trustCmd = &cobra.Command{
	Use:   "trust",
	Short: "Manage trusted device fingerprints",
}

var trustListCmd = &cobra.Command{
	Use:   "list",
	Short: "List trusted fingerprints",
	RunE: func(cmd *cobra.Command, args []string) error {
		list := trustedList()
		peerCache := discovery.NewPeerCache(logging.NewQuiet())
		type entry struct {
			Fingerprint string `json:"fingerprint"`
			Alias       string `json:"alias,omitempty"`
			IP          string `json:"ip,omitempty"`
			LastSeen    string `json:"lastSeen,omitempty"`
		}
		entries := make([]entry, 0, len(list))
		for _, fp := range list {
			e := entry{Fingerprint: fp}
			if d := peerCache.GetByFingerprint(fp); d != nil {
				e.Alias = d.Alias
				e.IP = d.IP
				if !d.GetLastSeen().IsZero() {
					e.LastSeen = d.GetLastSeen().Format(time.RFC3339)
				}
			}
			entries = append(entries, e)
		}
		if trustJSON {
			printJSON(entries)
			return nil
		}
		if len(entries) == 0 {
			cli.PrintInfo("No trusted fingerprints")
			return nil
		}
		for _, e := range entries {
			detail := ""
			if e.Alias != "" {
				detail = fmt.Sprintf(" (%s %s, last seen %s)", e.Alias, e.IP, e.LastSeen)
			}
			cli.PrintInfo("%s%s", e.Fingerprint, detail)
		}
		return nil
	},
}

// resolveFingerprint turns a user argument into a fingerprint.
func resolveFingerprint(ctx context.Context, arg string) (string, error) {
	if hexFingerprint.MatchString(arg) {
		return strings.ToLower(arg), nil
	}
	peerCache := discovery.NewPeerCache(logging.NewQuiet())
	if devices := peerCache.GetPeers(); len(devices) > 0 {
		if d, err := send.MatchRecipient(devices, arg); err == nil && d != nil && d.Fingerprint != "" {
			return d.Fingerprint, nil
		}
	}
	// Probe an address directly.
	if strings.Contains(arg, ":") || regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`).MatchString(arg) {
		ip, port, err := parseHostPort(arg, Cfg.Port)
		if err != nil {
			return "", err
		}
		dev, err := discovery.NewHTTPDiscovery(nil, Cfg.ToRegisterDto(), nil, logging.NewQuiet()).FetchDeviceInfo(ctx, ip, port)
		if err != nil {
			return "", fmt.Errorf("cannot reach %s: %w", arg, err)
		}
		if dev.Fingerprint == "" {
			return "", fmt.Errorf("device at %s did not report a fingerprint", arg)
		}
		cli.PrintInfo("Found %s at %s", dev.Alias, arg)
		return dev.Fingerprint, nil
	}
	return "", fmt.Errorf("no device matching %q in the peer cache; try an IP address or a full fingerprint", arg)
}

func parseHostPort(s string, defaultPort int) (net.IP, int, error) {
	host := s
	port := defaultPort
	if i := strings.LastIndex(s, ":"); i >= 0 && !strings.Contains(s[i+1:], ":") {
		host = s[:i]
		if _, err := fmt.Sscanf(s[i+1:], "%d", &port); err != nil {
			return nil, 0, fmt.Errorf("invalid port in %q", s)
		}
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip, port, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return nil, 0, fmt.Errorf("cannot resolve %q", host)
	}
	return ips[0], port, nil
}

// huhConfirm asks a yes/no question on the terminal.
func huhConfirm(title, description string, value *bool) error {
	return huh.NewConfirm().
		Title(title).
		Description(description).
		Value(value).
		Run()
}

var trustAddCmd = &cobra.Command{
	Use:   "add <alias|ip[:port]|fingerprint>",
	Short: "Trust a device by alias, address, or fingerprint",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		fp, err := resolveFingerprint(context.Background(), args[0])
		if err != nil {
			return err
		}
		list := trustedList()
		for _, existing := range list {
			if strings.EqualFold(existing, fp) {
				cli.PrintInfo("Already trusted: %s", fp)
				return nil
			}
		}
		if !trustYes && term.IsTerminal(int(os.Stdin.Fd())) {
			var ok bool
			if err := huhConfirm("Trust this device?", fp, &ok); err != nil || !ok {
				return fmt.Errorf("aborted")
			}
		}
		list = append(list, fp)
		if err := saveTrusted(list); err != nil {
			return err
		}
		cli.PrintSuccess("Trusted %s", fp)
		return nil
	},
}

var trustRemoveCmd = &cobra.Command{
	Use:   "remove <alias|fingerprint-prefix>",
	Short: "Stop trusting a device",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		arg := strings.ToLower(args[0])
		list := trustedList()
		var kept []string
		removed := 0
		for _, fp := range list {
			l := strings.ToLower(fp)
			if l == arg || strings.HasPrefix(l, arg) {
				removed++
				continue
			}
			kept = append(kept, fp)
		}
		if removed == 0 {
			// Try resolving via the peer cache alias.
			peerCache := discovery.NewPeerCache(logging.NewQuiet())
			if d := peerCache.GetByFingerprint(arg); d != nil {
				for _, fp := range list {
					if fp != d.Fingerprint {
						kept = append(kept, fp)
					} else {
						removed++
					}
				}
			}
		}
		if removed == 0 {
			return fmt.Errorf("no trusted fingerprint matching %q", args[0])
		}
		if err := saveTrusted(kept); err != nil {
			return err
		}
		cli.PrintSuccess("Removed %d trusted fingerprint(s)", removed)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(trustCmd)
	trustCmd.PersistentFlags().BoolVar(&trustJSON, "json", false, "JSON output")
	trustAddCmd.Flags().BoolVar(&trustYes, "yes", false, "Skip confirmation")
	trustCmd.AddCommand(trustListCmd, trustAddCmd, trustRemoveCmd)

	trustCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if h := help.GetCommandHelp("trust"); h != nil {
			help.ShowCommandHelp(*h)
		}
	})
}
