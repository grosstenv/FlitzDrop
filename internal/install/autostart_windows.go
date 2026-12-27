//go:build windows

package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "FlitzDrop"
)

func autostartPath() (string, error) {
	return `HKCU\` + runKeyPath + `\` + runValueName, nil
}

func enableAutostartFor(binaryPath string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open startup registry key: %w", err)
	}
	defer key.Close()

	if err := key.SetStringValue(runValueName, `"`+binaryPath+`"`); err != nil {
		return fmt.Errorf("write startup registry value: %w", err)
	}
	return nil
}

func disableAutostart() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return fmt.Errorf("open startup registry key: %w", err)
	}
	defer key.Close()

	if err := key.DeleteValue(runValueName); err != nil && err != registry.ErrNotExist {
		return fmt.Errorf("remove startup registry value: %w", err)
	}
	return nil
}

func isAutostartEnabled() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()

	value, _, err := key.GetStringValue(runValueName)
	return err == nil && strings.TrimSpace(value) != ""
}

func sendToShortcutPath() (string, error) {
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	if appData == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("determine home directory: %w", err)
		}
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	return filepath.Join(appData, "Microsoft", "Windows", "SendTo", "FlitzDrop.cmd"), nil
}

// createSendToCmd writes a plain batch launcher for the Windows "Send to"
// menu. No PowerShell, VBScript, or encoded payloads are used.
func createSendToCmd(shortcutPath, targetPath string) error {
	dir := filepath.Dir(shortcutPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create SendTo directory: %w", err)
	}
	// Remove the legacy .lnk launcher from older versions if present.
	_ = os.Remove(filepath.Join(dir, "FlitzDrop.lnk"))

	escapedTarget := strings.ReplaceAll(targetPath, "%", "%%")
	content := "@echo off\r\nstart \"\" \"" + escapedTarget + "\" send \"%~1\"\r\n"
	if err := os.WriteFile(shortcutPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write SendTo launcher: %w", err)
	}
	return nil
}
