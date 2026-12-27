// Package cmd defines the FlitzDrop command-line interface.
package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"flitzdrop/internal/config"
	"flitzdrop/internal/install"
	"flitzdrop/internal/tray"
)

var appIcon []byte

// SetAppIcon supplies the embedded application icon used by the system tray.
func SetAppIcon(icon []byte) {
	appIcon = icon
}

// NewRootCmd builds the root FlitzDrop command and its subcommands.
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
			// the tray starts.
			if err := install.EnsureInstalled(); err != nil {
				if cmd.ErrOrStderr() != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "Warning: automatic install failed: %v\n", err)
				}
				notifyInstallWarning(err)
			}
			return tray.Run(cmd.Context(), appIcon, cmd.OutOrStdout())
		},
	}

	rootCmd.AddCommand(
		newDaemonCmd(),
		newPeersCmd(),
		newSendCmd(),
		newRenameCmd(),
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
func debugLog(format string, args ...any) {
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "flitzdrop-debug.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[%s] pid=%d args=%q: "+format+"\n", append([]any{time.Now().Format("15:04:05.000"), os.Getpid(), os.Args}, args...)...)
}

func Execute() error {
	debugLog("Execute started")
	err := NewRootCmd().Execute()
	debugLog("Execute finished err=%v", err)
	return err
}
