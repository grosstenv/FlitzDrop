//go:build windows

package install

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	userPathEntry = `%LocalAppData%\FlitzDrop`
	envKeyPath    = `Environment`
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
)

func addToUserPath() error {
	return updateUserPath(true)
}

func removeFromUserPath() error {
	return updateUserPath(false)
}

func updateUserPath(add bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, envKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open user Environment registry key: %w", err)
	}
	defer key.Close()

	existing, _, err := key.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("read user PATH: %w", err)
	}

	if add {
		if pathListContains(existing, userPathEntry) {
			return nil
		}
		updated := userPathEntry
		if trimmed := strings.TrimRight(existing, ";"); strings.TrimSpace(trimmed) != "" {
			updated = trimmed + ";" + userPathEntry
		}
		if err := key.SetExpandStringValue("Path", updated); err != nil {
			return fmt.Errorf("write user PATH: %w", err)
		}
		broadcastEnvironmentChange()
		return nil
	}

	parts := strings.Split(existing, ";")
	kept := make([]string, 0, len(parts))
	changed := false
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}
		if samePathEntry(part, userPathEntry) {
			changed = true
			continue
		}
		kept = append(kept, part)
	}
	if !changed {
		return nil
	}
	if err := key.SetExpandStringValue("Path", strings.Join(kept, ";")); err != nil {
		return fmt.Errorf("write user PATH: %w", err)
	}
	broadcastEnvironmentChange()
	return nil
}

func pathListContains(list, target string) bool {
	for _, part := range strings.Split(list, ";") {
		if samePathEntry(part, target) {
			return true
		}
	}
	return false
}

func samePathEntry(a, b string) bool {
	na := normalizePathEntry(a)
	if na == "" {
		return false
	}
	nb := normalizePathEntry(b)
	return na == nb
}

func normalizePathEntry(entry string) string {
	value := strings.TrimSpace(entry)
	value = strings.Trim(value, `"`)
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if expanded, err := registry.ExpandString(value); err == nil && expanded != "" {
		value = expanded
	}
	value = filepath.Clean(value)
	value = strings.TrimRight(value, `\`)
	return strings.ToLower(value)
}

func broadcastEnvironmentChange() {
	param, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	const (
		hwndBroadcast       = 0xFFFF
		wmSettingChange     = 0x001A
		smtoAbortIfHung     = 0x0002
		timeoutMilliseconds = 5000
	)
	var result uintptr
	_, _, _ = procSendMessageTimeoutW.Call(
		hwndBroadcast,
		wmSettingChange,
		0,
		uintptr(unsafe.Pointer(param)),
		smtoAbortIfHung,
		timeoutMilliseconds,
		uintptr(unsafe.Pointer(&result)),
	)
	runtime.KeepAlive(param)
}
