package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"flitzdrop/internal/discovery"
)

const defaultDiscoveryTimeout = 3 * time.Second

func newPeersCmd() *cobra.Command {
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:   "peers",
		Short: "List FlitzDrop devices discovered on the local network",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()

			peers, err := discovery.DiscoverPeers(timeout)
			if err != nil {
				return err
			}

			if len(peers) == 0 {
				fmt.Fprintln(out, "No FlitzDrop devices found on the local network.")
				return nil
			}

			fmt.Fprintln(out, "Discovered FlitzDrop devices:")
			for _, peer := range peers {
				fmt.Fprintf(out, "  %s (%s)\n", peer.Name, peer.Address())
			}
			return nil
		},
	}

	cmd.Flags().DurationVar(&timeout, "timeout", defaultDiscoveryTimeout, "how long to wait for peer responses")
	return cmd
}
