//go:build windows

package cmd

import "flitzdrop/internal/ui"

// sendUsesNativeDialogs reports whether a single-path send should use the
// native Win32 dialogs. The Windows binary is built with -H=windowsgui, so
// Explorer launches (context menu and SendTo) have no console at all; never
// rely on stdin, stdout, or term there. A visible desktop session is enough
// to show the native peer picker and feedback dialogs.
func sendUsesNativeDialogs() bool {
	return ui.Available()
}
