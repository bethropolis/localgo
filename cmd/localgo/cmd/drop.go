package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/help"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/network"
	"github.com/bethropolis/localgo/pkg/server"
	"github.com/mdp/qrterminal/v3"
	"github.com/spf13/cobra"
)

var (
	dropport        int
	dropdir         string
	droppin         string
	dropautoAccept  bool
	dropexpires     string
	dropmaxFileSize string
	drophttps       bool
	dropquiet       bool
)

var dropCmd = &cobra.Command{
	Use:   "drop",
	Short: "Start a browser dropzone to receive files",
	RunE: func(cmd *cobra.Command, args []string) error {
		if dropport > 0 {
			Cfg.Port = dropport
		}
		if dropdir != "" {
			Cfg.DownloadDir = dropdir
		}
		if droppin != "" {
			Cfg.PIN = droppin
		}
		if dropautoAccept {
			Cfg.AutoAccept = true
		}
		if dropmaxFileSize != "" {
			n, err := cli.ParseSize(dropmaxFileSize)
			if err != nil {
				return fmt.Errorf("invalid --max-file-size: %w", err)
			}
			Cfg.MaxFileSize = n
		}
		Cfg.WebUpload = true
		// Browsers are happiest over HTTP; opt into HTTPS explicitly.
		Cfg.HttpsEnabled = drophttps
		if dropquiet {
			Cfg.Quiet = true
		}
		if !Cfg.AutoAccept && Cfg.PIN == "" && cli.IsContainer() {
			return fmt.Errorf("drop needs --pin or --auto-accept in a headless environment")
		}
		if err := os.MkdirAll(Cfg.DownloadDir, 0755); err != nil {
			return fmt.Errorf("failed to create download directory: %w", err)
		}

		var expires time.Duration
		if dropexpires != "" {
			d, err := time.ParseDuration(dropexpires)
			if err != nil {
				return fmt.Errorf("invalid --expires: %w", err)
			}
			expires = d
		}

		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		if expires > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, expires)
			defer cancel()
		}

		srv := server.NewServer(Cfg, logging.Global())
		ready := make(chan struct{}, 1)
		errCh := make(chan error, 1)
		go func() { errCh <- srv.Start(ctx, ready) }()

		select {
		case err := <-errCh:
			return fmt.Errorf("server failed: %w", err)
		case <-ready:
		}

		if !dropquiet {
			cli.PrintHeader("LocalGo Drop")
			cli.PrintInfo("Alias: %s", Cfg.Alias)
			cli.PrintInfo("Directory: %s", Cfg.DownloadDir)
			if Cfg.PIN != "" {
				cli.PrintInfo("PIN: required")
			}
			scheme := "http"
			if Cfg.HttpsEnabled {
				scheme = "https"
			}
			localIPs, _ := network.GetLocalIPAddresses()
			if len(localIPs) > 0 {
				url := fmt.Sprintf("%s://%s:%d/drop", scheme, localIPs[0].String(), Cfg.Port)
				cli.PrintInfo("Open: %s", url)
				qrterminal.GenerateHalfBlock(url, qrterminal.M, os.Stdout)
			}
			if expires > 0 {
				cli.PrintInfo("Expires at: %s", time.Now().Add(expires).Format(time.RFC3339))
			}
			cli.PrintWarning("Press Ctrl+C to stop")
		}

		return <-errCh
	},
}

func init() {
	rootCmd.AddCommand(dropCmd)
	dropCmd.Flags().IntVar(&dropport, "port", 0, "Port to run the server on")
	dropCmd.Flags().StringVar(&dropdir, "dir", "", "Download directory")
	dropCmd.Flags().StringVar(&droppin, "pin", "", "PIN for the dropzone")
	dropCmd.Flags().BoolVar(&dropautoAccept, "auto-accept", false, "Accept uploads without prompting")
	dropCmd.Flags().StringVar(&dropexpires, "expires", "", "Stop after a duration (e.g. 10m)")
	dropCmd.Flags().StringVar(&dropmaxFileSize, "max-file-size", "", "Maximum file size (e.g. 500MB)")
	dropCmd.Flags().BoolVar(&drophttps, "https", false, "Serve over HTTPS (browsers warn about the self-signed cert)")
	dropCmd.Flags().BoolVar(&dropquiet, "quiet", false, "Quiet mode")

	dropCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if h := help.GetCommandHelp("drop"); h != nil {
			help.ShowCommandHelp(*h)
		}
	})
}
