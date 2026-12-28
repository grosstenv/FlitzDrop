package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"flitzdrop/internal/discovery"
	"flitzdrop/internal/transfer"
)

func newTextCmd() *cobra.Command {
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:   "text <peer> <message>",
		Short: "Send a text message or link to a nearby device",
		Long: "Send a plain-text message or URL to a nearby FlitzDrop device. " +
			"Unknown peers require the 4-digit pairing PIN shown on the receiving device.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := findPeerByName(args[0], timeout)
			if err != nil {
				return err
			}
			message, err := transfer.SendText(*target, args[1])
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), message)
			return err
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", defaultDiscoveryTimeout, "how long to wait for peer responses")
	return cmd
}

func newClipCmd() *cobra.Command {
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:   "clip <peer>",
		Short: "Send the current clipboard text to a nearby device",
		Long: "Read the current system clipboard once and send its text to a nearby " +
			"FlitzDrop device, which copies it into its own clipboard and shows a notification.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := findPeerByName(args[0], timeout)
			if err != nil {
				return err
			}
			message, err := transfer.SendClipboard(*target)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), message)
			return err
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", defaultDiscoveryTimeout, "how long to wait for peer responses")
	return cmd
}

func findPeerByName(name string, timeout time.Duration) (*discovery.Peer, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("target device name cannot be empty")
	}
	peers, err := discovery.DiscoverPeers(timeout)
	if err != nil {
		return nil, err
	}
	for index := range peers {
		if strings.EqualFold(peers[index].Name, name) {
			target := peers[index]
			return &target, nil
		}
	}
	return nil, fmt.Errorf("no FlitzDrop device named %q was found on the local network", name)
}
