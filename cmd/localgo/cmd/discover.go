package cmd

import (
	"context"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/bethropolis/localgo/pkg/cli"
	"github.com/bethropolis/localgo/pkg/discovery"
	"github.com/bethropolis/localgo/pkg/help"
	"github.com/bethropolis/localgo/pkg/logging"
	"github.com/bethropolis/localgo/pkg/model"
	"github.com/bethropolis/localgo/pkg/network"
	"github.com/charmbracelet/huh/spinner"
	"github.com/spf13/cobra"
)

var (
	discovertimeout    int
	discoverjsonOutput bool
	discoverquiet      bool
)

var discoverCmd = &cobra.Command{
	Use:   "discover",
	Short: "Discover LocalGo devices on the network using multicast",
	RunE: func(cmd *cobra.Command, args []string) error {

		if !discoverquiet {
			cli.PrintHeader("Discovering devices")
			cli.PrintInfo("Timeout: %ds", discovertimeout)
			cli.PrintInfo("Multicast group: %s", Cfg.MulticastGroup)
		}

		// Initialize discovery service
		discoverySvcConfig := discovery.DefaultServiceConfig()
		discoverySvcConfig.MulticastConfig.Port = Cfg.Port
		discoverySvcConfig.MulticastConfig.MulticastAddr = fmt.Sprintf("%s:%d", Cfg.MulticastGroup, Cfg.Port)
		discoverySvcConfig.MulticastConfig.InterfaceName = Cfg.MulticastInterface
		multicastDto := Cfg.ToMulticastDto(false)

		multicast := discovery.NewMulticastDiscovery(discoverySvcConfig.MulticastConfig, multicastDto, logging.Global())

		peerCache := discovery.NewPeerCache(logging.Global())
		multicast.SetPeerCache(peerCache)

		discoverySvc := discovery.NewService(discoverySvcConfig, multicast, logging.Global())
		discoverySvc.SetPeerCache(peerCache)
		defer discoverySvc.Stop()

		discoverySvc.AddDeviceHandler(func(device *model.Device) {
			if !discoverquiet {
				alias := device.Alias
				if Cfg.Private {
					alias = cli.AnonymizedAlias(device)
				}
				logging.Global().Infof("Found: %s (%s) [%s] Port: %d", alias, device.IP, device.Protocol, device.Port)
				cli.PrintSuccess("Found: %s (%s) [%s] Port: %d", alias, device.IP, device.Protocol, device.Port)
			}
		})

		// LocalSend clients answer an announcement with an HTTP /register request, not over UDP. Listen for it and put
		// that port in the announcement, so the answers reach this process.
		announceDto := Cfg.ToMulticastDto(false)
		registerListener, listenErr := discovery.StartRegisterListenerForConfig(Cfg, discoverySvc.AddDevice)
		if listenErr != nil {
			logging.Global().Warnf("Cannot receive HTTP replies, only UDP answers will be seen: %v", listenErr)
			if !discoverquiet {
				cli.PrintWarning("Cannot receive HTTP replies, only UDP answers will be seen: %v", listenErr)
			}
		} else {
			defer registerListener.Close()
			announceDto.Port = registerListener.Port
			announceDto.Protocol = registerListener.Protocol
			if registerListener.PreferredPortErr != nil && !discoverquiet {
				cli.PrintWarning("Port %d is in use; replies will arrive on %d, which a firewall that only opens %d may block",
					Cfg.Port, registerListener.Port, Cfg.Port)
			}
		}

		if !discoverquiet {
			cli.PrintInfo("Port: %d", announceDto.Port)
			cli.PrintInfo("Protocol: %s", announceDto.Protocol)
		}

		// Perform discovery
		discoverCtx, cancel := context.WithTimeout(context.Background(), time.Duration(discovertimeout)*time.Second)
		defer cancel()

		var foundDevices []*model.Device
		var discErr error

		if !discoverquiet {
			_ = spinner.New().
				Title(fmt.Sprintf("Searching for devices on multicast group %s...", Cfg.MulticastGroup)).
				Action(func() {
					foundDevices, discErr = discoverySvc.Discover(discoverCtx, announceDto)
				}).
				Run()
		} else {
			foundDevices, discErr = discoverySvc.Discover(discoverCtx, announceDto)
		}

		if discErr != nil && !discoverquiet {
			logging.Global().Warnf("Discovery completed with warnings: %v", discErr)
			cli.PrintWarning("Discovery completed with warnings: %v", discErr)
		}

		// Fallback: if multicast finds nothing, try HTTP subnet scan
		if len(foundDevices) == 0 {
			if !discoverquiet {
				cli.PrintInfo("Multicast returned no devices. Falling back to HTTP subnet scan...")
			}
			localIPs, ipErr := network.GetLocalIPAddresses()
			if ipErr == nil && len(localIPs) > 0 {
				var scanIps []net.IP
				for _, ip := range localIPs {
					subnetIPs, err := network.GetUsableSubnetIPsFromIP(ip)
					if err == nil {
						scanIps = append(scanIps, subnetIPs...)
					}
				}
				registerDto := Cfg.ToRegisterDto()
				httpDiscoverer := discovery.NewHTTPDiscovery(nil, registerDto, nil, logging.Global())

				scanCtx, scanCancel := context.WithTimeout(context.Background(), time.Duration(discovertimeout)*time.Second)
				defer scanCancel()

				var scanDevices []*model.Device
				_ = spinner.New().
					Title(fmt.Sprintf("Scanning %d IP addresses on port %d...", len(scanIps), Cfg.Port)).
					Action(func() {
						scanDevices, _ = httpDiscoverer.ScanNetwork(scanCtx, scanIps, Cfg.Port)
					}).
					Run()

				foundDevices = scanDevices
			}

			// Filter out the local machine from results
			localIPs, _ = network.GetLocalIPAddresses()
			foundDevices = slices.DeleteFunc(foundDevices, func(d *model.Device) bool {
				for _, local := range localIPs {
					if d.IP == local.String() {
						return true
					}
				}
				return false
			})
		}

		if !discoverquiet && len(foundDevices) == 0 {
			logging.Global().Warnf("No devices discovered")
			cli.PrintWarning("No devices discovered. Check your firewall or network.")
		}

		return displayDevices(foundDevices, discoverjsonOutput, discoverquiet, "multicast discovery")
	},
}

func init() {
	rootCmd.AddCommand(discoverCmd)
	discoverCmd.Flags().IntVar(&discovertimeout, "timeout", 10, "Discovery timeout in seconds")
	discoverCmd.Flags().BoolVar(&discoverjsonOutput, "json", false, "Output in JSON format")
	discoverCmd.Flags().BoolVar(&discoverquiet, "quiet", false, "Quiet mode")

	discoverCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if h := help.GetCommandHelp("discover"); h != nil {
			help.ShowCommandHelp(*h)
		}
	})
}
