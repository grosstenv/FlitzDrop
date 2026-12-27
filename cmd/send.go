package cmd

import (
	"errors"
	"time"

	"github.com/spf13/cobra"

	"flitzdrop/internal/desktop"
	"flitzdrop/internal/sendflow"
)

func newSendCmd() *cobra.Command {
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:   "send [target-device-name] <file-or-folder-path>",
		Short: "Send a file or folder to a nearby FlitzDrop device",
		Long: "Stream a file or folder to a FlitzDrop device on the local network. When the target " +
			"device name is omitted, FlitzDrop scans nearby peers and opens the interactive native " +
			"peer picker so you can choose a target and send immediately.",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if len(args) == 1 {
				if sendUsesNativeDialogs() {
					return desktop.RunSendWindow(cmd.Context(), appIcon, args[0], out)
				}
				err := sendflow.Interactive(args[0], sendflow.Options{
					Timeout: timeout,
					Out:     out,
					Notify:  false,
				})
				if errors.Is(err, sendflow.ErrCanceled) {
					return nil
				}
				return err
			}
			return sendflow.SendNamed(args[0], args[1], timeout, out)
		},
	}

	cmd.Flags().DurationVar(&timeout, "timeout", defaultDiscoveryTimeout, "how long to wait for peer responses")
	return cmd
}
