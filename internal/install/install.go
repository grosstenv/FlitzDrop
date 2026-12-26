// Package install manages the user-level FlitzDrop installation, autostart
// entry, and file manager integration.
package install

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Result describes the paths created by Install.
type Result struct {
	ExecutablePath   string
	AutostartPath    string
	IntegrationPaths []string
}

// InstalledExecutablePath returns the per-user location where FlitzDrop is
// installed:
//
//	Linux/macOS: ~/.local/bin/flitzdrop
//	Windows:     %LocalAppData%\FlitzDrop\flitzdrop.exe
func InstalledExecutablePath() (string, error) {
	if runtime.GOOS == "windows" {
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			dir, err := os.UserCacheDir()
			if err != nil {
				return "", fmt.Errorf("determine LocalAppData directory: %w", err)
			}
			localAppData = dir
		}
		return filepath.Join(localAppData, "FlitzDrop", "flitzdrop.exe"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	return filepath.Join(home, ".local", "bin", "flitzdrop"), nil
}

// IsInstalled reports whether the per-user installed executable exists.
func IsInstalled() bool {
	path, err := InstalledExecutablePath()
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// EnsureInstalled performs the first-run user installation silently when the
// app is launched before the per-user installed copy exists. It is called when
// the app is launched without a subcommand (for example by double-clicking the
// downloaded binary).
func EnsureInstalled() error {
	if IsInstalled() {
		return nil
	}
	_, err := Install()
	return err
}

// Install copies the running executable to the per-user install location and
// enables both user-level autostart and the "Send with FlitzDrop" file manager
// integration. No administrator privileges are required.
func Install() (Result, error) {
	executablePath, err := InstalledExecutablePath()
	if err != nil {
		return Result{}, err
	}
	if err := copyExecutable(executablePath); err != nil {
		return Result{}, fmt.Errorf("copy executable to %s: %w", executablePath, err)
	}

	if err := enableAutostartFor(executablePath); err != nil {
		return Result{}, fmt.Errorf("enable autostart: %w", err)
	}

	if err := enableIntegration(executablePath); err != nil {
		return Result{}, fmt.Errorf("enable file manager integration: %w", err)
	}

	if err := addToUserPath(); err != nil {
		return Result{}, fmt.Errorf("add FlitzDrop to user PATH: %w", err)
	}

	autostartPath, _ := autostartPath()
	return Result{
		ExecutablePath:   executablePath,
		AutostartPath:    autostartPath,
		IntegrationPaths: integrationPaths(),
	}, nil
}

// Uninstall removes the file manager integration, autostart entry, and the
// per-user copy of the executable. Missing files are ignored.
func Uninstall() error {
	var errs []error

	if err := disableIntegration(); err != nil {
		errs = append(errs, fmt.Errorf("remove file manager integration: %w", err))
	}
	if err := disableAutostart(); err != nil {
		errs = append(errs, fmt.Errorf("remove autostart entry: %w", err))
	}
	if err := removeFromUserPath(); err != nil {
		errs = append(errs, fmt.Errorf("remove FlitzDrop from user PATH: %w", err))
	}

	executablePath, err := InstalledExecutablePath()
	if err != nil {
		errs = append(errs, err)
	} else if err := removeFile(executablePath); err != nil {
		errs = append(errs, fmt.Errorf("remove installed executable: %w", err))
	}

	return errors.Join(errs...)
}

// IsAutostartEnabled reports whether the user-level autostart entry exists.
func IsAutostartEnabled() bool {
	path, err := autostartPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

// EnableAutostart creates the user-level autostart entry. It prefers the
// installed executable and falls back to the currently running executable.
func EnableAutostart() error {
	target, err := autostartTarget()
	if err != nil {
		return err
	}
	return enableAutostartFor(target)
}

// DisableAutostart removes the user-level autostart entry.
func DisableAutostart() error {
	return disableAutostart()
}

// autostartTarget resolves which executable the autostart entry should launch.
func autostartTarget() (string, error) {
	if installed, err := InstalledExecutablePath(); err == nil {
		if info, statErr := os.Stat(installed); statErr == nil && !info.IsDir() {
			return installed, nil
		}
	}
	current, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate current executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(current); err == nil {
		current = resolved
	}
	return current, nil
}

func copyExecutable(dest string) error {
	source, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate current executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(source); err == nil {
		source = resolved
	}

	if sourceInfo, err := os.Stat(source); err == nil {
		if destInfo, err := os.Stat(dest); err == nil && os.SameFile(sourceInfo, destInfo) {
			return nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}

	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dest), ".flitzdrop-install-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	if err := os.Rename(tmpName, dest); err != nil {
		// A running FlitzDrop executable cannot be replaced on Windows. If an
		// installed copy already exists, keep it and continue the rest of the
		// installation instead of failing the launch.
		if existingExecutable(dest) && isReplacementBlockedError(err) {
			return nil
		}
		// On some platforms replacing an existing file in a separate step is
		// more reliable than a single rename.
		if removeErr := os.Remove(dest); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			if existingExecutable(dest) && isReplacementBlockedError(removeErr) {
				return nil
			}
			return err
		}
		if err := os.Rename(tmpName, dest); err != nil {
			if existingExecutable(dest) && isReplacementBlockedError(err) {
				return nil
			}
			return err
		}
	}
	cleanup = false
	_ = os.Chmod(dest, 0o755)
	return nil
}

func existingExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

// desktopExecQuote quotes a path for a freedesktop.org Desktop Entry Exec=
// field.
func desktopExecQuote(value string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"`", "\\`",
		`$`, `\$`,
		`%`, `%%`,
	)
	return `"` + replacer.Replace(value) + `"`
}
