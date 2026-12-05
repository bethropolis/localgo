package cmd

import (
	"context"
	"os/signal"
	"syscall"
	"time"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/help"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/pull"
	"github.com/bethropolis/localgo/pkg/ratelimit"
	"github.com/spf13/cobra"
)

var (
	pullfrom        string
	pulldir         string
	pullpin         string
	pullport        int
	pulltimeout     int
	pullall         bool
	pullfiles       []string
	pullconcurrency int
	pullrateLimit   string
	pulljson        bool
)

var pullCmd = &cobra.Command{
	Use:     "pull",
	Aliases: []string{"download"},
	Short:   "Download shared files from another LocalGo device",
	RunE: func(cmd *cobra.Command, args []string) error {
		if pulljson {
			cli.SetJSONMode(true)
		}
		logger := logging.Global()
		if cli.JSONMode() {
			logger = logging.NewQuiet()
		}

		var rate int64
		if pullrateLimit != "" {
			var err error
			if rate, err = ratelimit.ParseRate(pullrateLimit); err != nil {
				return err
			}
		}

		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()

		return pull.Pull(ctx, Cfg, pull.Options{
			From:        pullfrom,
			Dir:         pulldir,
			PIN:         pullpin,
			Port:        pullport,
			Timeout:     time.Duration(pulltimeout) * time.Second,
			All:         pullall,
			Files:       pullfiles,
			Concurrency: pullconcurrency,
			RateLimit:   rate,
		}, logger)
	},
}

func init() {
	rootCmd.AddCommand(pullCmd)
	pullCmd.Flags().StringVar(&pullfrom, "from", "", "Source device alias, IP, or host:port")
	pullCmd.Flags().StringVar(&pulldir, "dir", "", "Download directory (default: configured download dir)")
	pullCmd.Flags().StringVar(&pullpin, "pin", "", "PIN for the source device")
	pullCmd.Flags().IntVar(&pullport, "port", 0, "Source device port")
	pullCmd.Flags().IntVar(&pulltimeout, "timeout", 0, "Overall timeout in seconds (0 = none)")
	pullCmd.Flags().BoolVar(&pullall, "all", false, "Download all files without prompting")
	pullCmd.Flags().StringSliceVar(&pullfiles, "file", nil, "Only download files matching these globs")
	pullCmd.Flags().IntVar(&pullconcurrency, "concurrency", 4, "Parallel downloads")
	pullCmd.Flags().StringVar(&pullrateLimit, "rate-limit", "", "Download bandwidth cap (e.g. 10MB/s)")
	pullCmd.Flags().BoolVar(&pulljson, "json", false, "Machine-readable NDJSON events on stdout")

	pullCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if h := help.GetCommandHelp("pull"); h != nil {
			help.ShowCommandHelp(*h)
		}
	})
}
