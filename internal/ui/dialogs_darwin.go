//go:build darwin

package ui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"flitzdrop/internal/discovery"
)

func Available() bool {
	_, err := exec.LookPath("osascript")
	return err == nil
}

func PickFile(title string) (string, error) {
	const script = `try
    set chosenFile to choose file with prompt (system attribute "FD_TITLE")
    return POSIX path of chosenFile
on error number -128
    return ""
end try`
	output, err := runOsascript(script, map[string]string{"FD_TITLE": title})
	if err != nil {
		return "", err
	}
	return strings.TrimRight(output, "\r\n"), nil
}

func PromptText(title, prompt, initial string) (string, bool, error) {
	const script = `try
    set response to display dialog (system attribute "FD_PROMPT") default answer (system attribute "FD_INITIAL") with title (system attribute "FD_TITLE") buttons {"Cancel", "OK"} default button "OK"
    return "OK:" & (text returned of response)
on error number -128
    return ""
end try`
	output, err := runOsascript(script, map[string]string{
		"FD_TITLE":   title,
		"FD_PROMPT":  prompt,
		"FD_INITIAL": initial,
	})
	if err != nil {
		return "", false, err
	}
	output = strings.TrimRight(output, "\r\n")
	if !strings.HasPrefix(output, "OK:") {
		return "", false, nil
	}
	return strings.TrimPrefix(output, "OK:"), true, nil
}

func PickPeer(title, prompt string, peers []discovery.Peer) (*discovery.Peer, bool, error) {
	if len(peers) == 0 {
		return nil, false, nil
	}
	labels := make([]string, 0, len(peers))
	for _, peer := range peers {
		labels = append(labels, fmt.Sprintf("%s (%s)", peer.Name, peer.Address()))
	}
	const script = `set rawList to system attribute "FD_LIST"
set AppleScript's text item delimiters to linefeed
set labels to text items of rawList
try
    set chosen to choose from list labels with title (system attribute "FD_TITLE") with prompt (system attribute "FD_PROMPT") with multiple selections allowed false
    if chosen is false then
        return ""
    end if
    return item 1 of chosen
on error number -128
    return ""
end try`
	output, err := runOsascript(script, map[string]string{
		"FD_TITLE":  title,
		"FD_PROMPT": prompt,
		"FD_LIST":   strings.Join(labels, "\n"),
	})
	if err != nil {
		return nil, false, err
	}
	output = strings.TrimRight(output, "\r\n")
	if output == "" {
		return nil, false, nil
	}
	for index, label := range labels {
		if label == output {
			selected := peers[index]
			return &selected, true, nil
		}
	}
	return nil, false, fmt.Errorf("invalid peer selection %q", output)
}

func ShowPeers(title string, peers []discovery.Peer) error {
	if len(peers) == 0 {
		return ShowInfo(title, "No FlitzDrop devices found on the local network.")
	}
	labels := make([]string, 0, len(peers))
	for _, peer := range peers {
		labels = append(labels, fmt.Sprintf("%s (%s)", peer.Name, peer.Address()))
	}
	const script = `set rawList to system attribute "FD_LIST"
set AppleScript's text item delimiters to linefeed
set labels to text items of rawList
try
    choose from list labels with title (system attribute "FD_TITLE") with prompt "Discovered FlitzDrop devices:" with multiple selections allowed false
on error number -128
end try`
	_, err := runOsascript(script, map[string]string{
		"FD_TITLE": title,
		"FD_LIST":  strings.Join(labels, "\n"),
	})
	return err
}

func ShowInfo(title, message string) error {
	const script = `set title to system attribute "FD_TITLE"
set message to system attribute "FD_MESSAGE"
display dialog message with title title buttons {"OK"} default button "OK" with icon note`
	_, err := runOsascript(script, map[string]string{"FD_TITLE": title, "FD_MESSAGE": message})
	return err
}

func ShowError(title, message string) error {
	const script = `set title to system attribute "FD_TITLE"
set message to system attribute "FD_MESSAGE"
display dialog message with title title buttons {"OK"} default button "OK" with icon stop`
	_, err := runOsascript(script, map[string]string{"FD_TITLE": title, "FD_MESSAGE": message})
	return err
}

func runOsascript(script string, values map[string]string) (string, error) {
	cmd := exec.Command("osascript", "-e", script)
	env := os.Environ()
	for key, value := range values {
		env = append(env, key+"="+value)
	}
	cmd.Env = env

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
