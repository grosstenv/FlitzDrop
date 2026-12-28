//go:build darwin

package notify

import (
	"fmt"
	"os/exec"
)

func send(title, message string) error {
	script := `on run argv
display notification (item 2 of argv) with title (item 1 of argv)
end run`
	if err := exec.Command("osascript", "-e", script, title, message).Run(); err != nil {
		return fmt.Errorf("osascript notification: %w", err)
	}
	return nil
}
