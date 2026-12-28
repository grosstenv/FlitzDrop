package transfer

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"golang.org/x/term"
)

// PINRequest describes the peer that must be paired before a transfer.
type PINRequest struct {
	PeerName        string
	PeerDeviceID    string
	PeerFingerprint string
}

// PINPromptFunc asks the local user for the 4-digit pairing PIN displayed on
// the receiving device. Returning an error cancels pairing.
type PINPromptFunc func(PINRequest) (string, error)

var (
	defaultPromptMu sync.RWMutex
	defaultPrompt   PINPromptFunc
)

// SetDefaultPINPrompt installs the application-wide PIN prompt used when an
// Options value does not provide its own. The desktop/CLI layers use this to
// show a Fyne prompt when a graphical session is available.
func SetDefaultPINPrompt(prompt PINPromptFunc) {
	defaultPromptMu.Lock()
	defaultPrompt = prompt
	defaultPromptMu.Unlock()
}

func currentPINPrompt() PINPromptFunc {
	defaultPromptMu.RLock()
	prompt := defaultPrompt
	defaultPromptMu.RUnlock()
	return prompt
}

// ReadPINFromStdin reads a pairing PIN from an attached terminal. It is only
// called after the user explicitly initiated a send, never in the background.
func ReadPINFromStdin(req PINRequest) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New("pairing requires a terminal or desktop session to enter the 4-digit PIN")
	}
	fmt.Fprintf(os.Stderr, "Enter the 4-digit pairing PIN shown on %s: ", displayPeerName(req))
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", fmt.Errorf("read pairing PIN: %w", err)
	}
	pin := strings.TrimSpace(line)
	if pin == "" {
		return "", errors.New("pairing PIN cannot be empty")
	}
	return pin, nil
}

func resolvePINPrompt(options Options) PINPromptFunc {
	if options.PINPrompt != nil {
		return options.PINPrompt
	}
	if prompt := currentPINPrompt(); prompt != nil {
		return prompt
	}
	return ReadPINFromStdin
}

func displayPeerName(req PINRequest) string {
	if name := strings.TrimSpace(req.PeerName); name != "" {
		return name
	}
	if id := strings.TrimSpace(req.PeerDeviceID); id != "" {
		if len(id) > 8 {
			return id[:8]
		}
		return id
	}
	return "the receiving device"
}
