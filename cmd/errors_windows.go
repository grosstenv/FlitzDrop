//go:build windows

package cmd

import (
	"fmt"
	"os"

	"flitzdrop/internal/ui"
)

// ReportError shows an unhandled error to the user. The Windows binary uses
// the GUI subsystem (-H=windowsgui), so stderr is not visible when launched
// from Explorer; use the shared cross-platform Fyne dialog instead of exiting silently.
func ReportError(err error) {
	if err == nil || ui.IsReported(err) {
		return
	}
	if ui.Available() {
		_ = ui.ShowError("FlitzDrop", err.Error())
		return
	}
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
}

// notifyInstallWarning shows a non-fatal automatic-install failure using the
// cross-platform Fyne dialog when a desktop session is available.
func notifyInstallWarning(err error) {
	if err == nil || ui.IsReported(err) || !ui.Available() {
		return
	}
	_ = ui.ShowError("FlitzDrop", "FlitzDrop could not complete automatic installation:\n"+err.Error())
}
