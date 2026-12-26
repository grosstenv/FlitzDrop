package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"flitzdrop/internal/install"
)

func newInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Install FlitzDrop for the current user",
		Long: "Copy FlitzDrop to the per-user binary location, enable user-level autostart, " +
			"and add the \"Send with FlitzDrop\" file manager integration. No administrator " +
			"privileges are required.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := install.Install()
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Installed FlitzDrop executable: %s\n", result.ExecutablePath)
			if result.AutostartPath != "" {
				fmt.Fprintf(out, "Autostart entry: %s\n", result.AutostartPath)
			}
			if len(result.IntegrationPaths) > 0 {
				fmt.Fprintln(out, "File manager integration:")
				for _, path := range result.IntegrationPaths {
					fmt.Fprintf(out, "  %s\n", path)
				}
			}
			return nil
		},
	}
}

func newUninstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall",
		Short: "Remove the FlitzDrop user installation",
		Long: "Remove the user-level autostart entry, file manager integration, and " +
			"installed FlitzDrop executable. Settings and received files are kept.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := install.Uninstall(); err != nil {
				return err
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "FlitzDrop uninstalled.")
			return err
		},
	}
}
