package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/doctor"
	"github.com/bethropolis/localgo/pkg/help"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/spf13/cobra"
)

var (
	doctorJSON bool
	doctorPort int
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Diagnose configuration, network, and integration issues",
	RunE: func(cmd *cobra.Command, args []string) error {
		_ = logging.NewQuiet()
		results := doctor.Run(context.Background(), Cfg, doctor.Options{Port: doctorPort})

		if doctorJSON {
			printJSON(results)
		} else {
			cli.PrintHeader("LocalGo doctor")
			for _, r := range results {
				icon := "✓"
				switch r.Status {
				case doctor.StatusWarn:
					icon = "!"
				case doctor.StatusFail:
					icon = "✗"
				}
				fmt.Printf("%s %-6s %-22s %s\n", icon, r.Status, r.Name, r.Summary)
				if r.Hint != "" {
					fmt.Printf("        hint: %s\n", r.Hint)
				}
			}
		}

		if doctor.HasFailure(results) {
			os.Exit(1)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(doctorCmd)
	doctorCmd.Flags().BoolVar(&doctorJSON, "json", false, "JSON output")
	doctorCmd.Flags().IntVar(&doctorPort, "port", 0, "Port to probe (default: configured port)")

	doctorCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if h := help.GetCommandHelp("doctor"); h != nil {
			help.ShowCommandHelp(*h)
		}
	})
}
