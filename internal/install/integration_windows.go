//go:build windows

package install

import (
	"errors"
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

var windowsSendMenuKeys = []string{
	`Software\Classes\*\shell\FlitzDrop`,
	`Software\Classes\Directory\shell\FlitzDrop`,
}

func integrationPaths() []string {
	paths := make([]string, 0, len(windowsSendMenuKeys)+1)
	for _, key := range windowsSendMenuKeys {
		paths = append(paths, `HKCU\`+key)
	}
	if sendTo, err := sendToShortcutPath(); err == nil {
		paths = append(paths, sendTo)
	}
	return paths
}

func enableIntegration(executablePath string) error {
	for _, key := range windowsSendMenuKeys {
		if err := writeWindowsSendMenu(key, executablePath); err != nil {
			return err
		}
	}

	sendToPath, err := sendToShortcutPath()
	if err != nil {
		return err
	}
	// The "send" argument makes Windows invoke: flitzdrop.exe send "<file>".
	if err := createWindowsShortcut(sendToPath, executablePath, "send", filepath.Dir(executablePath), "Send with FlitzDrop"); err != nil {
		return err
	}
	return nil
}

func disableIntegration() error {
	var errs []error
	for _, key := range windowsSendMenuKeys {
		if err := deleteWindowsSendMenu(key); err != nil {
			errs = append(errs, err)
		}
	}
	if sendToPath, err := sendToShortcutPath(); err == nil {
		if err := removeFile(sendToPath); err != nil {
			errs = append(errs, err)
		}
	} else {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func writeWindowsSendMenu(keyPath, executablePath string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.WRITE)
	if err != nil {
		return fmt.Errorf("create registry key %s: %w", keyPath, err)
	}
	if err := key.SetStringValue("", "Send with FlitzDrop"); err != nil {
		_ = key.Close()
		return err
	}
	if err := key.SetStringValue("Icon", executablePath); err != nil {
		_ = key.Close()
		return err
	}
	_ = key.Close()

	commandKey, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath+`\command`, registry.WRITE)
	if err != nil {
		return fmt.Errorf("create registry command key for %s: %w", keyPath, err)
	}
	defer commandKey.Close()

	command := fmt.Sprintf(`"%s" send "%%1"`, executablePath)
	if err := commandKey.SetStringValue("", command); err != nil {
		return err
	}
	return nil
}

func deleteWindowsSendMenu(keyPath string) error {
	if err := registry.DeleteKey(registry.CURRENT_USER, keyPath+`\command`); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, keyPath); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}
