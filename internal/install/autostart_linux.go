//go:build linux

package install

import (
	"fmt"
	"os"
	"path/filepath"
)

func autostartPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	return filepath.Join(home, ".config", "autostart", "flitzdrop.desktop"), nil
}

func enableAutostartFor(executablePath string) error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Version=1.0
Name=FlitzDrop
Comment=Send and receive files on your local network
Exec=%s
Terminal=false
Categories=Utility;Network;
X-GNOME-Autostart-enabled=true
`, desktopExecQuote(executablePath))
	return writeFile(path, []byte(content), 0o644)
}

func disableAutostart() error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	return removeFile(path)
}

func isAutostartEnabled() bool {
	path, err := autostartPath()
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
