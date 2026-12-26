//go:build linux

package ui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"flitzdrop/internal/discovery"
)

func Available() bool {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		return true
	}
	if _, err := exec.LookPath("kdialog"); err == nil {
		return true
	}
	return false
}

func PickFile(title string) (string, error) {
	if path, err := exec.LookPath("zenity"); err == nil {
		output, canceled, err := runDialogCommand(path,
			"--file-selection",
			"--title="+title,
			"--filename="+homeDir()+"/",
		)
		if err != nil {
			return "", err
		}
		if canceled {
			return "", nil
		}
		return strings.TrimRight(output, "\r\n"), nil
	}
	if path, err := exec.LookPath("kdialog"); err == nil {
		output, canceled, err := runDialogCommand(path,
			"--title", title,
			"--getopenfilename", homeDir(),
		)
		if err != nil {
			return "", err
		}
		if canceled {
			return "", nil
		}
		return strings.TrimRight(output, "\r\n"), nil
	}
	return "", errors.New("no graphical dialog tool found (install zenity or kdialog)")
}

func PromptText(title, prompt, initial string) (string, bool, error) {
	if path, err := exec.LookPath("zenity"); err == nil {
		output, canceled, err := runDialogCommand(path,
			"--entry",
			"--title="+title,
			"--text="+prompt,
			"--entry-text="+initial,
		)
		if err != nil {
			return "", false, err
		}
		if canceled {
			return "", false, nil
		}
		return output, true, nil
	}
	if path, err := exec.LookPath("kdialog"); err == nil {
		output, canceled, err := runDialogCommand(path,
			"--title", title,
			"--inputbox", prompt, initial,
		)
		if err != nil {
			return "", false, err
		}
		if canceled {
			return "", false, nil
		}
		return output, true, nil
	}
	return "", false, errors.New("no graphical dialog tool found (install zenity or kdialog)")
}

func PickPeer(title, prompt string, peers []discovery.Peer) (*discovery.Peer, bool, error) {
	if len(peers) == 0 {
		return nil, false, nil
	}

	if path, err := exec.LookPath("zenity"); err == nil {
		args := []string{
			"--list",
			"--radiolist",
			"--title=" + title,
			"--text=" + prompt,
			"--column=Select",
			"--column=Device",
			"--column=Address",
			"--column=ID",
			"--hide-column=4",
			"--print-column=4",
			"--width=480",
			"--height=320",
			"--ok-label=Send",
			"--cancel-label=Cancel",
			"--",
		}
		for index, peer := range peers {
			selected := "FALSE"
			if index == 0 {
				selected = "TRUE"
			}
			args = append(args, selected, peer.Name, peer.Address(), strconv.Itoa(index))
		}
		output, canceled, err := runDialogCommand(path, args...)
		if err != nil {
			return nil, false, err
		}
		if canceled {
			return nil, false, nil
		}
		return parsePeerSelection(strings.TrimSpace(output), peers)
	}

	if path, err := exec.LookPath("kdialog"); err == nil {
		args := []string{"--title", title, "--menu", prompt}
		for index, peer := range peers {
			args = append(args, strconv.Itoa(index), fmt.Sprintf("%s (%s)", peer.Name, peer.Address()))
		}
		output, canceled, err := runDialogCommand(path, args...)
		if err != nil {
			return nil, false, err
		}
		if canceled {
			return nil, false, nil
		}
		return parsePeerSelection(strings.TrimSpace(output), peers)
	}

	return nil, false, errors.New("no graphical dialog tool found (install zenity or kdialog)")
}

func ShowPeers(title string, peers []discovery.Peer) error {
	if len(peers) == 0 {
		return ShowInfo(title, "No FlitzDrop devices found on the local network.")
	}

	if path, err := exec.LookPath("zenity"); err == nil {
		args := []string{
			"--list",
			"--title=" + title,
			"--text=Discovered FlitzDrop devices:",
			"--column=Device",
			"--column=Address",
			"--width=480",
			"--height=320",
			"--ok-label=Close",
			"--",
		}
		for _, peer := range peers {
			args = append(args, peer.Name, peer.Address())
		}
		_, _, err := runDialogCommand(path, args...)
		return err
	}
	if path, err := exec.LookPath("kdialog"); err == nil {
		args := []string{"--title", title, "--text", "Discovered FlitzDrop devices:", "--list", "--column", "Device", "--column", "Address"}
		for _, peer := range peers {
			args = append(args, peer.Name, peer.Address())
		}
		_, _, err := runDialogCommand(path, args...)
		return err
	}
	return errors.New("no graphical dialog tool found (install zenity or kdialog)")
}

func ShowInfo(title, message string) error {
	if path, err := exec.LookPath("zenity"); err == nil {
		_, _, err := runDialogCommand(path, "--info", "--title="+title, "--text="+message)
		return err
	}
	if path, err := exec.LookPath("kdialog"); err == nil {
		_, _, err := runDialogCommand(path, "--title", title, "--msgbox", message)
		return err
	}
	return errors.New("no graphical dialog tool found (install zenity or kdialog)")
}

func ShowError(title, message string) error {
	if path, err := exec.LookPath("zenity"); err == nil {
		_, _, err := runDialogCommand(path, "--error", "--title="+title, "--text="+message)
		return err
	}
	if path, err := exec.LookPath("kdialog"); err == nil {
		_, _, err := runDialogCommand(path, "--title", title, "--error", message)
		return err
	}
	return errors.New("no graphical dialog tool found (install zenity or kdialog)")
}

func runDialogCommand(path string, args ...string) (string, bool, error) {
	cmd := exec.Command(path, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return strings.TrimRight(stdout.String(), "\r\n"), false, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		message := strings.TrimSpace(stderr.String())
		if exitErr.ExitCode() == 1 {
			lower := strings.ToLower(message)
			if strings.Contains(lower, "cannot open display") ||
				(strings.Contains(lower, "display") && (strings.Contains(lower, "fail") || strings.Contains(lower, "not"))) {
				return "", false, fmt.Errorf("dialog failed: %s", message)
			}
			return "", true, nil
		}
		if message != "" {
			return "", false, fmt.Errorf("dialog failed: %s", message)
		}
	}
	return "", false, err
}

func parsePeerSelection(output string, peers []discovery.Peer) (*discovery.Peer, bool, error) {
	if output == "" {
		return nil, false, nil
	}
	index, err := strconv.Atoi(strings.TrimSpace(output))
	if err != nil || index < 0 || index >= len(peers) {
		return nil, false, fmt.Errorf("invalid peer selection %q", output)
	}
	selected := peers[index]
	return &selected, true, nil
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "."
	}
	return home
}
