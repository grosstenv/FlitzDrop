// Package cmd defines the FlitzDrop command-line interface.
package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"flitzdrop/internal/config"
	"flitzdrop/internal/desktop"
	"flitzdrop/internal/install"
	"flitzdrop/internal/transfer"
	"flitzdrop/internal/ui"
)

var appIcon []byte

// SetAppIcon supplies the embedded application icon used by the desktop app.
func SetAppIcon(icon []byte) {
	appIcon = icon
}

// NewRootCmd builds the root FlitzDrop command and its subcommands.
func init() {
	cobra.MousetrapHelpText = ""
	transfer.SetDefaultPINPrompt(func(req transfer.PINRequest) (string, error) {
		if ui.Available() {
			prompt := fmt.Sprintf("Enter the 4-digit PIN shown on %s:", req.PeerName)
			value, ok, err := ui.PromptText("FlitzDrop Pairing", prompt, "")
			if err != nil {
				return "", err
			}
			if !ok {
				return "", errors.New("pairing canceled")
			}
			return strings.TrimSpace(value), nil
		}
		return transfer.ReadPINFromStdin(req)
	})
}

func confirmPairing(req transfer.ApprovalRequest) bool {
	if !ui.Available() {
		return false
	}
	message := fmt.Sprintf(
		"%s (%s) wants to send you files or text.\nDevice ID: %s\nCertificate fingerprint: %s",
		req.PeerName,
		req.RemoteAddr,
		req.DeviceID,
		req.Fingerprint,
	)
	accepted, err := ui.ConfirmPairing("FlitzDrop - Pairing Request", message, req.PIN)
	if err != nil {
		return false
	}
	return accepted
}

func NewRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:           "flitzdrop",
		Short:         "Send files instantly to nearby devices on your local network",
		Long:          "FlitzDrop is a zero-configuration tool for sending files and folders\nto nearby devices on your local network.",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Launching the app directly (for example by double-clicking the
			// downloaded binary) installs it for the current user silently so
			// context menu, SendTo, Startup, and PATH entries are ready before
			// the desktop app and tray start.
			if err := install.EnsureInstalled(); err != nil {
				if cmd.ErrOrStderr() != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "Warning: automatic install failed: %v\n", err)
				}
				notifyInstallWarning(err)
			}
			return desktop.Run(cmd.Context(), appIcon, cmd.OutOrStdout())
		},
	}

	rootCmd.AddCommand(
		newDaemonCmd(),
		newPeersCmd(),
		newSendCmd(),
		newTextCmd(),
		newClipCmd(),
		newRenameCmd(),
		newCheckUpdateCmd(),
		newInstallCmd(),
		newUninstallCmd(),
	)
	return rootCmd
}

func newRenameCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rename <new-name>",
		Short: "Change the device nickname",
		Long:  "Change the device nickname FlitzDrop uses to identify this computer on the local network.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			newName := strings.TrimSpace(args[0])
			if newName == "" {
				return errors.New("device nickname cannot be empty")
			}

			cfg, err := config.LoadExisting()
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					return err
				}
				cfg = &config.Config{}
			}

			if err := cfg.Rename(newName); err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Device nickname changed to %q.\n", cfg.Nickname)
			return err
		},
	}
}

// Execute runs the FlitzDrop CLI.
func Execute() error {
	return NewRootCmd().Execute()
}
