//go:build darwin

package install

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
)

func autostartPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	return filepath.Join(home, "Library", "LaunchAgents", "com.flitzdrop.app.plist"), nil
}

func enableAutostartFor(executablePath string) error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	escaped := html.EscapeString(executablePath)
	content := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>com.flitzdrop.app</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<false/>
</dict>
</plist>
`, escaped)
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
