package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"flitzdrop/internal/update"
)

func newCheckUpdateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "check-update",
		Short: "Check GitHub Releases for a newer FlitzDrop version",
		Long: "Query the GitHub Releases API for grosstenv/FlitzDrop and compare semantic versions. " +
			"No download or executable replacement is performed; when an update is available the release notes and download page are shown.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 20*time.Second)
			defer cancel()
			result, err := update.Check(ctx, update.CurrentVersion)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if !result.UpdateAvailable {
				_, err := fmt.Fprintf(out, "FlitzDrop %s is up to date (latest release: %s).\n", result.CurrentVersion, result.LatestVersion)
				return err
			}
			fmt.Fprintf(out, "Update available: %s -> %s\n", result.CurrentVersion, result.LatestVersion)
			if result.Release.Name != "" {
				fmt.Fprintf(out, "Release: %s\n", result.Release.Name)
			}
			fmt.Fprintf(out, "Release notes:\n%s\n\n", result.Release.Notes)
			fmt.Fprintf(out, "Open this page in your browser to download the update: %s\n", result.Release.URL)
			return nil
		},
	}
}
