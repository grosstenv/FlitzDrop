//go:build windows

package install

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unicode/utf16"
)

func windowsAppDataDir() (string, error) {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("determine AppData directory: %w", err)
		}
		appData = dir
	}
	return appData, nil
}

func autostartPath() (string, error) {
	appData, err := windowsAppDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "FlitzDrop.lnk"), nil
}

func sendToShortcutPath() (string, error) {
	appData, err := windowsAppDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(appData, "Microsoft", "Windows", "SendTo", "FlitzDrop.lnk"), nil
}

func enableAutostartFor(executablePath string) error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	return createWindowsShortcut(path, executablePath, "", filepath.Dir(executablePath), "FlitzDrop")
}

func disableAutostart() error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	return removeFile(path)
}

// createWindowsShortcut writes a .lnk file using the built-in WScript.Shell
// COM automation. All user-supplied strings are passed as base64 environment
// variables so paths with spaces or quotes are handled safely.
func createWindowsShortcut(lnkPath, targetPath, arguments, workingDir, description string) error {
	if err := os.MkdirAll(filepath.Dir(lnkPath), 0o755); err != nil {
		return err
	}

	const script = `$decode = {
    param([string]$value)
    [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($value))
}
$ws = New-Object -ComObject WScript.Shell
$shortcut = $ws.CreateShortcut((& $decode $env:FLITZDROP_LNK))
$shortcut.TargetPath = (& $decode $env:FLITZDROP_TARGET)
$shortcut.Arguments = (& $decode $env:FLITZDROP_ARGS)
$shortcut.WorkingDirectory = (& $decode $env:FLITZDROP_WORKDIR)
$shortcut.Description = (& $decode $env:FLITZDROP_DESC)
$shortcut.IconLocation = (& $decode $env:FLITZDROP_ICON)
$shortcut.Save()
`
	cmd := exec.Command(
		"powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-WindowStyle", "Hidden",
		"-EncodedCommand", encodeWindowsPowerShell(script),
	)
	cmd.Env = append(os.Environ(),
		"FLITZDROP_LNK="+base64.StdEncoding.EncodeToString([]byte(lnkPath)),
		"FLITZDROP_TARGET="+base64.StdEncoding.EncodeToString([]byte(targetPath)),
		"FLITZDROP_ARGS="+base64.StdEncoding.EncodeToString([]byte(arguments)),
		"FLITZDROP_WORKDIR="+base64.StdEncoding.EncodeToString([]byte(workingDir)),
		"FLITZDROP_DESC="+base64.StdEncoding.EncodeToString([]byte(description)),
		"FLITZDROP_ICON="+base64.StdEncoding.EncodeToString([]byte(targetPath+",0")),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if output, err := cmd.CombinedOutput(); err != nil {
		message := string(output)
		if message == "" {
			return err
		}
		return fmt.Errorf("%w: %s", err, message)
	}
	return nil
}

func encodeWindowsPowerShell(script string) string {
	codeUnits := utf16.Encode([]rune(script))
	data := make([]byte, len(codeUnits)*2)
	for index, codeUnit := range codeUnits {
		binary.LittleEndian.PutUint16(data[index*2:], codeUnit)
	}
	return base64.StdEncoding.EncodeToString(data)
}
