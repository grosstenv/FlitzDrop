//go:build linux

package notify

import (
	"fmt"
	"os/exec"
)

func send(title, message string) error {
	if _, err := exec.LookPath("notify-send"); err != nil {
		return fmt.Errorf("notify-send not found: %w", err)
	}
	if err := exec.Command("notify-send", "--app-name=FlitzDrop", "--expire-time=8000", title, message).Run(); err != nil {
		return fmt.Errorf("notify-send: %w", err)
	}
	return nil
}
