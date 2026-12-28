// Package ui provides Fyne-based cross-platform dialogs used by the
// interactive send flow and the application launcher.
package ui

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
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

// OpenURL opens an http(s) URL in the user's default browser.
func OpenURL(rawURL string) error {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
		return fmt.Errorf("unsupported URL scheme: %s", rawURL)
	}
	var command string
	var args []string
	switch runtime.GOOS {
	case "windows":
		command = "rundll32"
		args = []string{"url.dll,FileProtocolHandler", rawURL}
	case "darwin":
		command = "open"
		args = []string{rawURL}
	default:
		command = "xdg-open"
		args = []string{rawURL}
	}
	if err := exec.Command(command, args...).Start(); err != nil {
		return fmt.Errorf("open %s with %s: %w", rawURL, command, err)
	}
	return nil
}
