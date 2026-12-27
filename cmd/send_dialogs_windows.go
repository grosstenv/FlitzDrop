//go:build windows

package cmd

import "flitzdrop/internal/ui"

// sendUsesNativeDialogs reports whether a single-path send should use the
// cross-platform Fyne dialogs. The Windows binary is built with -H=windowsgui, so
// Explorer launches (context menu and SendTo) have no console at all; never
// rely on stdin, stdout, or term there. A graphical desktop session is enough
// to show the Fyne peer picker and feedback dialogs.
func sendUsesNativeDialogs() bool {
	return ui.Available()
}
