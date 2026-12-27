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

func installAutostart(binaryPath string) error {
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

func uninstallAutostart() error {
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

func installSendTo(binaryPath string) error {
	sendToDir, err := windowsSendToDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(sendToDir, 0o755); err != nil {
		return fmt.Errorf("create SendTo directory: %w", err)
	}

	// Clean up any legacy .lnk shortcut if present.
	_ = os.Remove(filepath.Join(sendToDir, "FlitzDrop.lnk"))

	cmdPath := filepath.Join(sendToDir, "FlitzDrop.cmd")
	escaped := strings.ReplaceAll(binaryPath, "%", "%%")
	content := "@echo off\r\nstart \"\" \"" + escaped + "\" send \"%~1\"\r\n"
	if err := os.WriteFile(cmdPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write SendTo launcher: %w", err)
	}
	return nil
}

func uninstallSendTo() error {
	sendToDir, err := windowsSendToDir()
	if err != nil {
		return err
	}
	for _, name := range []string{"FlitzDrop.lnk", "FlitzDrop.cmd"} {
		path := filepath.Join(sendToDir, name)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", name, err)
		}
	}
	return nil
}

func windowsSendToDir() (string, error) {
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	if appData == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("determine home directory: %w", err)
		}
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	return filepath.Join(appData, "Microsoft", "Windows", "SendTo"), nil
}
