package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"flitzdrop/internal/clipboard"
	"flitzdrop/internal/discovery"
	"flitzdrop/internal/notify"
)

const (
	// TextPath receives a short plain-text message from a trusted peer.
	TextPath = "/text"
	// ClipboardPath receives clipboard text and copies it into the local
	// system clipboard after authenticating the sender.
	ClipboardPath = "/clipboard"

	maxSharedTextBytes = 1 << 20
)

func (s *Server) handleText(w http.ResponseWriter, r *http.Request) {
	s.receiveSharedText(w, r, TextPath)
}

func (s *Server) handleClipboard(w http.ResponseWriter, r *http.Request) {
	s.receiveSharedText(w, r, ClipboardPath)
}

func (s *Server) receiveSharedText(w http.ResponseWriter, r *http.Request, endpoint string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed; use POST")
		return
	}
	_, _, peerName, ok := s.ensureTrusted(w, r)
	if !ok {
		return
	}

	data, err := io.ReadAll(io.LimitReader(r.Body, maxSharedTextBytes+1))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "could not read shared text")
		return
	}
	if len(data) > maxSharedTextBytes {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "shared text is too large")
		return
	}
	text := string(data)
	if strings.TrimSpace(text) == "" {
		writeJSONError(w, http.StatusBadRequest, "shared text is empty")
		return
	}

	if endpoint == ClipboardPath {
		if err := clipboard.WriteText(text); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "could not copy received text to the clipboard")
			return
		}
		_ = notify.Send("FlitzDrop - Clipboard received", fmt.Sprintf("Clipboard updated from %s: %s", peerName, summarizeText(text)))
		writeJSON(w, http.StatusOK, map[string]any{"status": "copied", "from": peerName})
		return
	}

	_ = notify.Send("FlitzDrop - Message from "+peerName, summarizeText(text))
	writeJSON(w, http.StatusOK, map[string]any{"status": "delivered", "from": peerName})
}

func summarizeText(text string) string {
	cleaned := strings.Join(strings.Fields(text), " ")
	runes := []rune(cleaned)
	if len(runes) > 180 {
		return string(runes[:177]) + "..."
	}
	return cleaned
}

// SendText sends a plain-text message to a peer, pairing with a 4-digit PIN on
// first contact. The message is never read from the clipboard automatically.
func SendText(target discovery.Peer, message string) (string, error) {
	return SendTextWithOptions(target, message, Options{})
}

// SendTextWithOptions is SendText with context, prompt and progress options.
func SendTextWithOptions(target discovery.Peer, message string, options Options) (string, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return "", errors.New("message cannot be empty")
	}
	if len(message) > maxSharedTextBytes {
		return "", errors.New("message is too large")
	}
	return postSharedText(target, TextPath, message, options)
}

// SendClipboard explicitly reads the local clipboard and sends it to target.
func SendClipboard(target discovery.Peer) (string, error) {
	return SendClipboardWithOptions(target, Options{})
}

// SendClipboardWithOptions is SendClipboard with options.
func SendClipboardWithOptions(target discovery.Peer, options Options) (string, error) {
	text, err := clipboard.ReadText()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		return "", errors.New("the local clipboard does not contain any text")
	}
	return postSharedText(target, ClipboardPath, text, options)
}

func postSharedText(target discovery.Peer, endpointPath, text string, options Options) (string, error) {
	client, local, err := prepareClient(target, options)
	if err != nil {
		return "", err
	}
	defer client.CloseIdleConnections()

	endpoint, err := peerEndpoint(target, endpointPath)
	if err != nil {
		return "", err
	}
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(text))
	if err != nil {
		return "", fmt.Errorf("create text request: %w", err)
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	req.Header.Set(HeaderDeviceName, local.name)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("send text to %s: %w", target.Name, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", fmt.Errorf("read server response: %w", err)
	}
	if isPairingRequired(resp) {
		return "", pairingRequiredError(target, body)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		var payload struct {
			Error string `json:"error"`
		}
		message := strings.TrimSpace(string(body))
		if json.Unmarshal(body, &payload) == nil && payload.Error != "" {
			message = payload.Error
		}
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		return "", fmt.Errorf("server returned %s: %s", resp.Status, message)
	}
	if endpointPath == ClipboardPath {
		return fmt.Sprintf("Clipboard sent to %s.", target.Name), nil
	}
	return fmt.Sprintf("Message sent to %s.", target.Name), nil
}
