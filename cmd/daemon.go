package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"flitzdrop/internal/config"
	"flitzdrop/internal/transfer"
)

func newDaemonCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "daemon",
		Short: "Run the FlitzDrop receiver and local discovery service",
		Long:  "Start the HTTP receiver and expose this device on the local network for TCP peer discovery.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()

			cfg, err := config.LoadWithIO(cmd.InOrStdin(), out)
			if err != nil {
				return err
			}

			server, err := transfer.NewServerWithConfig(cfg)
			if err != nil {
				return err
			}
			server.SetNickname(cfg.Nickname)
			server.SetApprovalHandler(confirmPairing)
			port, err := server.Start()
			if err != nil {
				return err
			}

			fmt.Fprintf(out, "FlitzDrop daemon started as %q on HTTPS port %d.\n", cfg.Nickname, port)
			fmt.Fprintf(out, "Receiving files in: %s\n", server.DownloadsDir())
			fmt.Fprintln(out, "Press Ctrl+C to stop.")

			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			<-ctx.Done()

			fmt.Fprintln(out, "Stopping FlitzDrop daemon...")

			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := server.Shutdown(shutdownCtx); err != nil {
				return fmt.Errorf("shut down HTTP server: %w", err)
			}
			return nil
		},
	}
}
