//go:build windows

package ui

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"

	"flitzdrop/internal/discovery"
)

func Available() bool {
	_, err := exec.LookPath("powershell.exe")
	return err == nil
}

type powershellPeer struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

func PickFile(title string) (string, error) {
	const script = `Add-Type -AssemblyName System.Windows.Forms
$title = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_TITLE))
$dialog = New-Object System.Windows.Forms.OpenFileDialog
$dialog.Title = $title
$dialog.Filter = 'All files (*.*)|*.*'
$dialog.Multiselect = $false
$dialog.CheckFileExists = $true
if ($dialog.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {
    $bytes = [Text.Encoding]::UTF8.GetBytes($dialog.FileName)
    Write-Output ([Convert]::ToBase64String($bytes))
}`
	output, err := runPowerShell(script, map[string]string{"FD_TITLE": title})
	if err != nil {
		return "", err
	}
	output = strings.TrimSpace(output)
	if output == "" {
		return "", nil
	}
	decoded, err := base64.StdEncoding.DecodeString(output)
	if err != nil {
		return "", fmt.Errorf("decode file picker result: %w", err)
	}
	return string(decoded), nil
}

func PromptText(title, prompt, initial string) (string, bool, error) {
	const script = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$title = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_TITLE))
$prompt = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_PROMPT))
$initial = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_INITIAL))
$form = New-Object System.Windows.Forms.Form
$form.Text = $title
$form.ClientSize = New-Object System.Drawing.Size(380, 130)
$form.StartPosition = 'CenterScreen'
$form.FormBorderStyle = 'FixedDialog'
$form.MaximizeBox = $false
$form.MinimizeBox = $false
$form.Topmost = $true
$label = New-Object System.Windows.Forms.Label
$label.Text = $prompt
$label.Location = New-Object System.Drawing.Point(12, 12)
$label.Size = New-Object System.Drawing.Size(356, 20)
$textBox = New-Object System.Windows.Forms.TextBox
$textBox.Text = $initial
$textBox.Location = New-Object System.Drawing.Point(12, 38)
$textBox.Size = New-Object System.Drawing.Size(356, 24)
$ok = New-Object System.Windows.Forms.Button
$ok.Text = 'OK'
$ok.DialogResult = [System.Windows.Forms.DialogResult]::OK
$ok.Location = New-Object System.Drawing.Point(212, 82)
$cancel = New-Object System.Windows.Forms.Button
$cancel.Text = 'Cancel'
$cancel.DialogResult = [System.Windows.Forms.DialogResult]::Cancel
$cancel.Location = New-Object System.Drawing.Point(293, 82)
$form.Controls.Add($label)
$form.Controls.Add($textBox)
$form.Controls.Add($ok)
$form.Controls.Add($cancel)
$form.AcceptButton = $ok
$form.CancelButton = $cancel
$form.ActiveControl = $textBox
if ($form.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {
    $bytes = [Text.Encoding]::UTF8.GetBytes($textBox.Text)
    Write-Output ('OK:' + [Convert]::ToBase64String($bytes))
}`
	output, err := runPowerShell(script, map[string]string{
		"FD_TITLE":   title,
		"FD_PROMPT":  prompt,
		"FD_INITIAL": initial,
	})
	if err != nil {
		return "", false, err
	}
	output = strings.TrimSpace(output)
	if !strings.HasPrefix(output, "OK:") {
		return "", false, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(output, "OK:"))
	if err != nil {
		return "", false, fmt.Errorf("decode nickname prompt result: %w", err)
	}
	return string(decoded), true, nil
}

func PickPeer(title, prompt string, peers []discovery.Peer) (*discovery.Peer, bool, error) {
	if len(peers) == 0 {
		return nil, false, nil
	}
	list := make([]powershellPeer, 0, len(peers))
	for _, peer := range peers {
		list = append(list, powershellPeer{Name: peer.Name, Address: peer.Address()})
	}
	peersJSON, err := json.Marshal(list)
	if err != nil {
		return nil, false, err
	}

	const script = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$title = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_TITLE))
$prompt = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_PROMPT))
$json = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_PEERS))
$peerList = @(ConvertFrom-Json $json)
$form = New-Object System.Windows.Forms.Form
$form.Text = $title
$form.ClientSize = New-Object System.Drawing.Size(440, 330)
$form.StartPosition = 'CenterScreen'
$form.FormBorderStyle = 'FixedDialog'
$form.MaximizeBox = $false
$form.MinimizeBox = $false
$form.Topmost = $true
$label = New-Object System.Windows.Forms.Label
$label.Text = $prompt
$label.Location = New-Object System.Drawing.Point(12, 12)
$label.Size = New-Object System.Drawing.Size(416, 32)
$list = New-Object System.Windows.Forms.ListBox
$list.Location = New-Object System.Drawing.Point(12, 50)
$list.Size = New-Object System.Drawing.Size(416, 220)
$list.IntegralHeight = $false
foreach ($peer in $peerList) {
    $display = '{0} ({1})' -f $peer.name, $peer.address
    $list.Items.Add($display) | Out-Null
}
if ($list.Items.Count -gt 0) {
    $list.SelectedIndex = 0
}
$ok = New-Object System.Windows.Forms.Button
$ok.Text = 'Send'
$ok.DialogResult = [System.Windows.Forms.DialogResult]::OK
$ok.Location = New-Object System.Drawing.Point(272, 282)
$cancel = New-Object System.Windows.Forms.Button
$cancel.Text = 'Cancel'
$cancel.DialogResult = [System.Windows.Forms.DialogResult]::Cancel
$cancel.Location = New-Object System.Drawing.Point(353, 282)
$form.Controls.Add($label)
$form.Controls.Add($list)
$form.Controls.Add($ok)
$form.Controls.Add($cancel)
$form.AcceptButton = $ok
$form.CancelButton = $cancel
$form.ActiveControl = $list
if ($form.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK -and $list.SelectedIndex -ge 0) {
    Write-Output $list.SelectedIndex
}`
	output, err := runPowerShell(script, map[string]string{
		"FD_TITLE":  title,
		"FD_PROMPT": prompt,
		"FD_PEERS":  string(peersJSON),
	})
	if err != nil {
		return nil, false, err
	}
	output = strings.TrimSpace(output)
	if output == "" {
		return nil, false, nil
	}
	var index int
	if _, err := fmt.Sscanf(output, "%d", &index); err != nil || index < 0 || index >= len(peers) {
		return nil, false, fmt.Errorf("invalid peer selection %q", output)
	}
	selected := peers[index]
	return &selected, true, nil
}

func ShowPeers(title string, peers []discovery.Peer) error {
	if len(peers) == 0 {
		return ShowInfo(title, "No FlitzDrop devices found on the local network.")
	}
	list := make([]powershellPeer, 0, len(peers))
	for _, peer := range peers {
		list = append(list, powershellPeer{Name: peer.Name, Address: peer.Address()})
	}
	peersJSON, err := json.Marshal(list)
	if err != nil {
		return err
	}
	const script = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$title = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_TITLE))
$json = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_PEERS))
$peerList = @(ConvertFrom-Json $json)
$form = New-Object System.Windows.Forms.Form
$form.Text = $title
$form.ClientSize = New-Object System.Drawing.Size(440, 330)
$form.StartPosition = 'CenterScreen'
$form.FormBorderStyle = 'FixedDialog'
$form.MaximizeBox = $false
$form.MinimizeBox = $false
$form.Topmost = $true
$label = New-Object System.Windows.Forms.Label
$label.Text = 'Discovered FlitzDrop devices:'
$label.Location = New-Object System.Drawing.Point(12, 12)
$label.Size = New-Object System.Drawing.Size(416, 20)
$list = New-Object System.Windows.Forms.ListBox
$list.Location = New-Object System.Drawing.Point(12, 40)
$list.Size = New-Object System.Drawing.Size(416, 230)
$list.IntegralHeight = $false
foreach ($peer in $peerList) {
    $display = '{0} ({1})' -f $peer.name, $peer.address
    $list.Items.Add($display) | Out-Null
}
$close = New-Object System.Windows.Forms.Button
$close.Text = 'Close'
$close.DialogResult = [System.Windows.Forms.DialogResult]::OK
$close.Location = New-Object System.Drawing.Point(353, 282)
$form.Controls.Add($label)
$form.Controls.Add($list)
$form.Controls.Add($close)
$form.AcceptButton = $close
$form.CancelButton = $close
if ($form.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {
}`
	_, err = runPowerShell(script, map[string]string{
		"FD_TITLE": title,
		"FD_PEERS": string(peersJSON),
	})
	return err
}

func ShowInfo(title, message string) error {
	return showMessageBox(title, message, "info")
}

func ShowError(title, message string) error {
	return showMessageBox(title, message, "error")
}

func showMessageBox(title, message, kind string) error {
	const script = `Add-Type -AssemblyName System.Windows.Forms
$title = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_TITLE))
$message = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($env:FD_MESSAGE))
if ($env:FD_KIND -eq 'error') {
    $icon = [System.Windows.Forms.MessageBoxIcon]::Error
} else {
    $icon = [System.Windows.Forms.MessageBoxIcon]::Information
}
[System.Windows.Forms.MessageBox]::Show($message, $title, [System.Windows.Forms.MessageBoxButtons]::OK, $icon) | Out-Null`
	_, err := runPowerShell(script, map[string]string{
		"FD_TITLE":   title,
		"FD_MESSAGE": message,
		"FD_KIND":    kind,
	})
	return err
}

func runPowerShell(script string, values map[string]string) (string, error) {
	cmd := exec.Command(
		"powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-STA",
		"-ExecutionPolicy", "Bypass",
		"-WindowStyle", "Hidden",
		"-EncodedCommand", encodePowerShell(script),
	)
	env := os.Environ()
	for key, value := range values {
		env = append(env, key+"="+base64.StdEncoding.EncodeToString([]byte(value)))
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message != "" {
			return "", fmt.Errorf("dialog failed: %w: %s", err, message)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", fmt.Errorf("dialog failed with exit code %d", exitErr.ExitCode())
		}
		return "", err
	}
	return strings.TrimRight(stdout.String(), "\r\n"), nil
}

func encodePowerShell(script string) string {
	codeUnits := utf16.Encode([]rune(script))
	data := make([]byte, len(codeUnits)*2)
	for index, codeUnit := range codeUnits {
		binary.LittleEndian.PutUint16(data[index*2:], codeUnit)
	}
	return base64.StdEncoding.EncodeToString(data)
}
