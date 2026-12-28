//go:build windows

package notify

import (
	"encoding/base64"
	"fmt"
	"os/exec"
	"syscall"
	"unicode/utf16"
)

func send(title, message string) error {
	titleB64 := base64.StdEncoding.EncodeToString([]byte(title))
	messageB64 := base64.StdEncoding.EncodeToString([]byte(message))
	script := fmt.Sprintf(`
$title = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('%s'))
$message = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('%s'))
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
$template = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$nodes = $template.GetElementsByTagName('text')
$nodes.Item(0).AppendChild($template.CreateTextNode($title)) | Out-Null
$nodes.Item(1).AppendChild($template.CreateTextNode($message)) | Out-Null
$toast = [Windows.UI.Notifications.ToastNotification]::new($template)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('FlitzDrop').Show($toast)
`, titleB64, messageB64)
	encoded := encodeUTF16LE(script)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encoded)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("windows toast notification: %w", err)
	}
	return nil
}

func encodeUTF16LE(text string) string {
	units := utf16.Encode([]rune(text))
	raw := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		raw = append(raw, byte(unit), byte(unit>>8))
	}
	return base64.StdEncoding.EncodeToString(raw)
}
