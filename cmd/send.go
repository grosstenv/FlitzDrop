package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"flitzdrop/internal/discovery"
	"flitzdrop/internal/transfer"
)

func newSendCmd() *cobra.Command {
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:   "send <target-device-name> <file-or-folder-path>",
		Short: "Send a file or folder to a nearby FlitzDrop device",
		Long:  "Discover a FlitzDrop device by name on the local network and stream a file or folder to it.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			targetName := strings.TrimSpace(args[0])
			if targetName == "" {
				return errors.New("target device name cannot be empty")
			}

			localPath, err := filepath.Abs(args[1])
			if err != nil {
				return fmt.Errorf("resolve source path: %w", err)
			}
			info, err := os.Stat(localPath)
			if err != nil {
				return fmt.Errorf("cannot access %q: %w", args[1], err)
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				return fmt.Errorf("%q is not a regular file or directory", args[1])
			}

			peers, err := discovery.DiscoverPeers(timeout)
			if err != nil {
				return err
			}

			var target *discovery.Peer
			for i := range peers {
				if strings.EqualFold(peers[i].Name, targetName) {
					target = &peers[i]
					break
				}
			}
			if target == nil {
				return fmt.Errorf("no FlitzDrop device named %q was found on the local network", args[0])
			}

			kind := "file"
			if info.IsDir() {
				kind = "directory"
			}
			fmt.Fprintf(out, "Sending %s %q to %s (%s)...\n", kind, filepath.Base(localPath), target.Name, target.Address())

			message, err := transfer.Send(*target, localPath)
			if err != nil {
				return fmt.Errorf("send to %s failed: %w", target.Name, err)
			}

			fmt.Fprintf(out, "Sent to %s: %s\n", target.Name, message)
			return nil
		},
	}

	cmd.Flags().DurationVar(&timeout, "timeout", defaultDiscoveryTimeout, "how long to wait for peer responses")
	return cmd
}
