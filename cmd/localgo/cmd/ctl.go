package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/events"
	"github.com/bethropolis/localgo/pkg/help"
	"github.com/bethropolis/localgo/pkg/ipc"
	"github.com/bethropolis/localgo/pkg/server/handlers"
	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
)

var (
	ctlSocket string
	ctlJSON   bool
	ctlLastID uint64
)

func ctlClient() *ipc.Client {
	return ipc.NewClient(ctlSocket)
}

// signalContext returns a context cancelled on Ctrl+C/SIGTERM.
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

var ctlCmd = &cobra.Command{
	Use:   "ctl",
	Short: "Control a running LocalGo daemon over its IPC socket",
}

var ctlStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show daemon status",
	RunE: func(cmd *cobra.Command, args []string) error {
		c := ctlClient()
		if err := c.CheckSocket(); err != nil {
			return err
		}
		st, err := c.Status(context.Background())
		if err != nil {
			return err
		}
		if ctlJSON {
			printJSON(st)
			return nil
		}
		cli.PrintHeader("LocalGo daemon")
		cli.PrintInfo("Alias: %s", st.Alias)
		cli.PrintInfo("Port: %d (%s)", st.Port, st.Protocol)
		cli.PrintInfo("Version: %s", st.Version)
		cli.PrintInfo("Download dir: %s", st.DownloadDir)
		cli.PrintInfo("Auto-accept: %v", st.AutoAccept)
		cli.PrintInfo("Pending transfers: %d", st.PendingCount)
		return nil
	},
}

var ctlDevicesCmd = &cobra.Command{
	Use:   "devices",
	Short: "List peers known to the daemon",
	RunE: func(cmd *cobra.Command, args []string) error {
		c := ctlClient()
		if err := c.CheckSocket(); err != nil {
			return err
		}
		devices, err := c.Devices(context.Background())
		if err != nil {
			return err
		}
		if ctlJSON {
			printJSON(devices)
			return nil
		}
		if len(devices) == 0 {
			cli.PrintInfo("No devices discovered yet")
			return nil
		}
		for _, d := range devices {
			cli.PrintInfo("%s (%s:%d) [%s]", d.Alias, d.IP, d.Port, d.Protocol)
		}
		return nil
	},
}

var ctlPendingCmd = &cobra.Command{
	Use:   "pending",
	Short: "List transfers awaiting approval",
	RunE: func(cmd *cobra.Command, args []string) error {
		c := ctlClient()
		if err := c.CheckSocket(); err != nil {
			return err
		}
		pending, err := c.Pending(context.Background())
		if err != nil {
			return err
		}
		if ctlJSON {
			printJSON(pending)
			return nil
		}
		if len(pending) == 0 {
			cli.PrintInfo("No pending transfers")
			return nil
		}
		for _, p := range pending {
			cli.PrintInfo("%s from %s (%s) - %d file(s)", p.ID, p.SenderAlias, p.SenderIP, len(p.Files))
		}
		return nil
	},
}

func resolvePendingID(c *ipc.Client, prefix string) (string, error) {
	pending, err := c.Pending(context.Background())
	if err != nil {
		return "", err
	}
	var matches []string
	for _, p := range pending {
		if p.ID == prefix {
			return p.ID, nil
		}
		if strings.HasPrefix(p.ID, prefix) {
			matches = append(matches, p.ID)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return "", fmt.Errorf("no pending transfer matching %q", prefix)
	default:
		return "", fmt.Errorf("ambiguous pending ID %q matches %d transfers", prefix, len(matches))
	}
}

func ctlDecide(accept bool) error {
	c := ctlClient()
	if err := c.CheckSocket(); err != nil {
		return err
	}
	id, err := resolvePendingID(c, ctlDecideID)
	if err != nil {
		return err
	}
	if err := c.Decide(context.Background(), id, accept); err != nil {
		return err
	}
	if accept {
		cli.PrintSuccess("Accepted %s", id)
	} else {
		cli.PrintSuccess("Rejected %s", id)
	}
	return nil
}

var ctlDecideID string

var ctlAcceptCmd = &cobra.Command{
	Use:   "accept <pendingId>",
	Short: "Accept a pending transfer",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctlDecideID = args[0]
		return ctlDecide(true)
	},
}

var ctlRejectCmd = &cobra.Command{
	Use:   "reject <pendingId>",
	Short: "Reject a pending transfer",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctlDecideID = args[0]
		return ctlDecide(false)
	},
}

func formatEvent(e events.Event) string {
	data, _ := json.Marshal(e.Data)
	return fmt.Sprintf("[%d] %s %s", e.ID, e.Type, string(data))
}

var ctlEventsCmd = &cobra.Command{
	Use:   "events",
	Short: "Stream daemon events",
	RunE: func(cmd *cobra.Command, args []string) error {
		c := ctlClient()
		if err := c.CheckSocket(); err != nil {
			return err
		}
		ctx, stop := signalContext()
		defer stop()
		return c.StreamEvents(ctx, ctlLastID, func(e events.Event) error {
			if ctlJSON {
				printJSON(e)
			} else {
				fmt.Println(formatEvent(e))
			}
			return nil
		})
	},
}

var ctlWatchCmd = &cobra.Command{
	Use:   "watch",
	Short: "Stream events and prompt to accept/reject transfers",
	RunE: func(cmd *cobra.Command, args []string) error {
		c := ctlClient()
		if err := c.CheckSocket(); err != nil {
			return err
		}
		ctx, stop := signalContext()
		defer stop()
		return c.StreamEvents(ctx, 0, func(e events.Event) error {
			if e.Type != events.TypeTransferPending {
				if !ctlJSON {
					fmt.Println(formatEvent(e))
				}
				return nil
			}
			var p handlers.PendingTransfer
			data, _ := json.Marshal(e.Data)
			_ = json.Unmarshal(data, &p)
			cli.PrintInfo("\nIncoming from %s (%s): %d file(s)", p.SenderAlias, p.SenderIP, len(p.Files))

			var accept bool
			if err := huh.NewConfirm().
				Title("Accept this transfer?").
				Value(&accept).
				Run(); err != nil {
				return nil
			}
			if err := c.Decide(ctx, p.ID, accept); err != nil {
				cli.PrintWarning("Decision failed: %v", err)
			}
			return nil
		})
	},
}

func init() {
	rootCmd.AddCommand(ctlCmd)
	ctlCmd.PersistentFlags().StringVar(&ctlSocket, "socket", "", "IPC socket path (default: user cache dir)")
	ctlCmd.PersistentFlags().BoolVar(&ctlJSON, "json", false, "JSON output")

	ctlEventsCmd.Flags().Uint64Var(&ctlLastID, "last-id", 0, "Resume after this event ID")

	ctlCmd.AddCommand(ctlStatusCmd, ctlDevicesCmd, ctlPendingCmd, ctlAcceptCmd, ctlRejectCmd, ctlEventsCmd, ctlWatchCmd)

	ctlCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if h := help.GetCommandHelp("ctl"); h != nil {
			help.ShowCommandHelp(*h)
		}
	})
}
