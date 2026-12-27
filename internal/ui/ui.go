// Package ui provides Fyne-based cross-platform dialogs used by the
// interactive send flow and the application launcher.
package ui

import (
	"fmt"
	"os/exec"
	"runtime"
)

// OpenFolder opens path in the operating system's file manager.
func OpenFolder(path string) error {
	var command string
	switch runtime.GOOS {
	case "windows":
		command = "explorer.exe"
	case "darwin":
		command = "open"
	default:
		command = "xdg-open"
	}
	if err := exec.Command(command, path).Start(); err != nil {
		return fmt.Errorf("open %s with %s: %w", path, command, err)
	}
	return nil
}
