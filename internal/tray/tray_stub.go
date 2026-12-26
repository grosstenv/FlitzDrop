//go:build (!linux && !windows && !darwin) || (darwin && !cgo)

package tray

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

// Run starts the receiver daemon in builds where the platform tray is not
// available (for example a CGO-disabled macOS cross-compile).
func Run(ctx context.Context, _ []byte, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}
	cfg, instance, err := startDaemon()
	if err != nil {
		return err
	}
	defer shutdownDaemon(instance)

	fmt.Fprintf(out, "FlitzDrop started as %q on HTTP port %d.\n", cfg.Nickname, instance.Port())
	fmt.Fprintf(out, "Receiving files in: %s\n", instance.DownloadsDir())
	fmt.Fprintln(out, "System tray is unavailable in this build; running the background daemon. Press Ctrl+C to stop.")

	signalCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-signalCtx.Done()
	return nil
}
