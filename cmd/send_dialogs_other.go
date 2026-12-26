//go:build !windows

package cmd

import (
	"os"

	"golang.org/x/term"

	"flitzdrop/internal/ui"
)

// sendUsesNativeDialogs reports whether a single-path send was launched
// without an interactive terminal (for example from a Linux file manager
// action) and native dialogs should be used for the peer picker and feedback.
func sendUsesNativeDialogs() bool {
	return !term.IsTerminal(int(os.Stdout.Fd())) && ui.Available()
}
