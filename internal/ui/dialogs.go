package ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"flitzdrop/internal/discovery"
)

const (
	helperArg       = "__flitzdrop_dialog"
	dialogAppID     = "io.flitzdrop.dialog"
	kindInfo        = "info"
	kindError       = "error"
	kindPeers       = "peers"
	kindPickPeer    = "pick-peer"
	kindPickFile    = "pick-file"
	kindPromptText  = "prompt-text"
	kindConfirmPair = "confirm-pair"
	errNoDisplayMsg = "graphical desktop session is not available"
)

type dialogRequest struct {
	Kind    string           `json:"kind"`
	Title   string           `json:"title,omitempty"`
	Message string           `json:"message,omitempty"`
	Prompt  string           `json:"prompt,omitempty"`
	Initial string           `json:"initial,omitempty"`
	PIN     string           `json:"pin,omitempty"`
	Peers   []discovery.Peer `json:"peers,omitempty"`
}

type dialogResponse struct {
	Canceled bool            `json:"canceled,omitempty"`
	Path     string          `json:"path,omitempty"`
	Text     string          `json:"text,omitempty"`
	Accepted bool            `json:"accepted,omitempty"`
	Peer     *discovery.Peer `json:"peer,omitempty"`
}

// Available reports whether a graphical desktop session can display Fyne
// dialogs.
func Available() bool {
	switch runtime.GOOS {
	case "linux":
		return strings.TrimSpace(os.Getenv("DISPLAY")) != "" ||
			strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
	case "windows", "darwin":
		return true
	default:
		return false
	}
}

// PickFile shows a native Fyne file picker.
func PickFile(title string) (string, error) {
	resp, err := runDialog(dialogRequest{Kind: kindPickFile, Title: title})
	if err != nil {
		return "", err
	}
	if resp.Canceled {
		return "", nil
	}
	return resp.Path, nil
}

// PromptText shows a single-line text prompt and returns the entered value.
func PromptText(title, prompt, initial string) (string, bool, error) {
	resp, err := runDialog(dialogRequest{
		Kind:    kindPromptText,
		Title:   title,
		Prompt:  prompt,
		Initial: initial,
	})
	if err != nil {
		return "", false, err
	}
	if resp.Canceled {
		return "", false, nil
	}
	return resp.Text, true, nil
}

// ConfirmPairing asks the local user to accept or reject an unknown peer. The
// 4-digit PIN shown here must be entered on the sending device.
func ConfirmPairing(title, message, pin string) (bool, error) {
	resp, err := runDialog(dialogRequest{
		Kind:    kindConfirmPair,
		Title:   title,
		Message: message,
		PIN:     pin,
	})
	if err != nil {
		return false, err
	}
	if resp.Canceled {
		return false, nil
	}
	return resp.Accepted, nil
}

// PickPeer lets the user choose one of the discovered peers.
func PickPeer(title, prompt string, peers []discovery.Peer) (*discovery.Peer, bool, error) {
	if len(peers) == 0 {
		return nil, false, nil
	}
	resp, err := runDialog(dialogRequest{
		Kind:   kindPickPeer,
		Title:  title,
		Prompt: prompt,
		Peers:  peers,
	})
	if err != nil {
		return nil, false, err
	}
	if resp.Canceled || resp.Peer == nil {
		return nil, false, nil
	}
	selected := *resp.Peer
	return &selected, true, nil
}

// ShowPeers displays the discovered FlitzDrop peers.
func ShowPeers(title string, peers []discovery.Peer) error {
	if len(peers) == 0 {
		return ShowInfo(title, "No FlitzDrop devices found on the local network.")
	}
	var b strings.Builder
	b.WriteString("Discovered FlitzDrop devices:\n\n")
	for _, peer := range peers {
		b.WriteString("• ")
		b.WriteString(peer.DisplayLabel())
		b.WriteByte('\n')
	}
	_, err := runDialog(dialogRequest{Kind: kindPeers, Title: title, Message: b.String()})
	return err
}

// ShowInfo shows an informational Fyne dialog.
func ShowInfo(title, message string) error {
	_, err := runDialog(dialogRequest{Kind: kindInfo, Title: title, Message: message})
	return err
}

// ShowError shows an error Fyne dialog.
func ShowError(title, message string) error {
	_, err := runDialog(dialogRequest{Kind: kindError, Title: title, Message: message})
	return err
}

// RunHelper runs the hidden dialog helper mode used to display a Fyne dialog in
// a dedicated process. This keeps Fyne's single event loop isolated from the
// caller and allows both the desktop app and CLI dialogs to coexist cleanly.
func RunHelper(args []string) (bool, error) {
	if len(args) == 0 || args[0] != helperArg {
		return false, nil
	}
	if len(args) != 3 {
		return true, errors.New("invalid dialog helper arguments")
	}
	return true, runDialogHelper(args[1], args[2])
}

func runDialog(req dialogRequest) (dialogResponse, error) {
	if !Available() {
		return dialogResponse{}, errors.New(errNoDisplayMsg)
	}
	exe, err := os.Executable()
	if err != nil {
		return dialogResponse{}, fmt.Errorf("locate executable: %w", err)
	}
	reqFile, err := os.CreateTemp("", "flitzdrop-dialog-*.req.json")
	if err != nil {
		return dialogResponse{}, fmt.Errorf("create dialog request: %w", err)
	}
	reqPath := reqFile.Name()
	defer os.Remove(reqPath)

	encoder := json.NewEncoder(reqFile)
	if err := encoder.Encode(req); err != nil {
		_ = reqFile.Close()
		return dialogResponse{}, fmt.Errorf("write dialog request: %w", err)
	}
	if err := reqFile.Close(); err != nil {
		return dialogResponse{}, fmt.Errorf("close dialog request: %w", err)
	}
	respPath := reqPath + ".res.json"
	defer os.Remove(respPath)

	cmd := exec.Command(exe, helperArg, reqPath, respPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			return dialogResponse{}, fmt.Errorf("dialog failed: %w", err)
		}
		return dialogResponse{}, fmt.Errorf("dialog failed: %w: %s", err, detail)
	}
	data, err := os.ReadFile(respPath)
	if err != nil {
		return dialogResponse{}, fmt.Errorf("read dialog response: %w", err)
	}
	var resp dialogResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return dialogResponse{}, fmt.Errorf("decode dialog response: %w", err)
	}
	return resp, nil
}

func runDialogHelper(reqPath, respPath string) error {
	data, err := os.ReadFile(reqPath)
	if err != nil {
		return fmt.Errorf("read dialog request: %w", err)
	}
	var req dialogRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return fmt.Errorf("decode dialog request: %w", err)
	}

	fyneApp := app.NewWithID(dialogAppID)
	title := req.Title
	if strings.TrimSpace(title) == "" {
		title = "FlitzDrop"
	}
	window := fyneApp.NewWindow(title)
	var once sync.Once
	finish := func(resp dialogResponse) {
		once.Do(func() {
			payload, err := json.Marshal(resp)
			if err == nil {
				err = os.WriteFile(respPath, payload, 0o600)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "write dialog response: %v\n", err)
			}
			fyneApp.Quit()
		})
	}
	window.SetCloseIntercept(func() {
		finish(dialogResponse{Canceled: true})
	})

	var picker *dialog.FileDialog
	switch req.Kind {
	case kindInfo, kindError, kindPeers:
		label := widget.NewLabel(req.Message)
		label.Wrapping = fyne.TextWrapWord
		ok := widget.NewButton("OK", func() { finish(dialogResponse{}) })
		if req.Kind == kindError {
			ok.Importance = widget.DangerImportance
		}
		window.SetContent(container.NewBorder(
			nil,
			container.NewCenter(ok),
			nil, nil,
			container.NewPadded(label),
		))
		window.Resize(fyne.NewSize(480, 220))

	case kindPickPeer:
		if len(req.Peers) == 0 {
			return errors.New("no peers to choose")
		}
		selected := 0
		list := widget.NewList(
			func() int { return len(req.Peers) },
			func() fyne.CanvasObject {
				return widget.NewLabel("Template Device")
			},
			func(id widget.ListItemID, obj fyne.CanvasObject) {
				if id >= 0 && int(id) < len(req.Peers) {
					obj.(*widget.Label).SetText(req.Peers[id].DisplayLabel())
				}
			},
		)
		list.OnSelected = func(id widget.ListItemID) {
			if id >= 0 && int(id) < len(req.Peers) {
				selected = int(id)
			}
		}
		cancel := widget.NewButton("Cancel", func() { finish(dialogResponse{Canceled: true}) })
		send := widget.NewButton("Send", func() {
			if selected >= 0 && selected < len(req.Peers) {
				chosen := req.Peers[selected]
				finish(dialogResponse{Peer: &chosen})
			}
		})
		send.Importance = widget.HighImportance
		prompt := widget.NewLabel(req.Prompt)
		prompt.Wrapping = fyne.TextWrapWord
		window.SetContent(container.NewBorder(
			container.NewPadded(prompt),
			container.NewHBox(layout.NewSpacer(), cancel, send),
			nil, nil,
			list,
		))
		window.Resize(fyne.NewSize(520, 360))
		fyneApp.Lifecycle().SetOnStarted(func() {
			if len(req.Peers) > 0 {
				list.Select(0)
			}
		})

	case kindConfirmPair:
		message := widget.NewLabel(req.Message)
		message.Wrapping = fyne.TextWrapWord
		pinLabel := widget.NewLabelWithStyle("Pairing PIN: "+req.PIN, fyne.TextAlignCenter, fyne.TextStyle{Bold: true, Monospace: true})
		hint := widget.NewLabel("Only accept if you initiated this transfer and the sender can enter this PIN.")
		hint.Wrapping = fyne.TextWrapWord
		reject := widget.NewButton("Reject", func() { finish(dialogResponse{Canceled: true}) })
		accept := widget.NewButton("Accept", func() { finish(dialogResponse{Accepted: true}) })
		accept.Importance = widget.HighImportance
		window.SetContent(container.NewBorder(
			nil,
			container.NewVBox(widget.NewSeparator(), container.NewHBox(layout.NewSpacer(), reject, accept)),
			nil, nil,
			container.NewPadded(container.NewVBox(
				widget.NewLabelWithStyle("Incoming pairing request", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
				message,
				widget.NewSeparator(),
				pinLabel,
				hint,
			)),
		))
		window.Resize(fyne.NewSize(500, 280))

	case kindPromptText:
		entry := widget.NewEntry()
		entry.SetText(req.Initial)
		accept := func() {
			finish(dialogResponse{Text: entry.Text})
		}
		entry.OnSubmitted = func(string) { accept() }
		cancel := widget.NewButton("Cancel", func() { finish(dialogResponse{Canceled: true}) })
		ok := widget.NewButton("OK", accept)
		ok.Importance = widget.HighImportance
		prompt := widget.NewLabel(req.Prompt)
		prompt.Wrapping = fyne.TextWrapWord
		window.SetContent(container.NewBorder(
			container.NewPadded(prompt),
			container.NewHBox(layout.NewSpacer(), cancel, ok),
			nil, nil,
			entry,
		))
		window.Resize(fyne.NewSize(480, 210))

	case kindPickFile:
		window.SetContent(container.NewCenter(widget.NewLabel("Select a file...")))
		window.Resize(fyne.NewSize(920, 640))
		picker = dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
			if err != nil {
				finish(dialogResponse{Canceled: true})
				return
			}
			if reader == nil {
				finish(dialogResponse{Canceled: true})
				return
			}
			uri := reader.URI()
			_ = reader.Close()
			path, pathErr := pathFromURI(uri)
			if pathErr != nil {
				finish(dialogResponse{Canceled: true})
				return
			}
			finish(dialogResponse{Path: path})
		}, window)
		fyneApp.Lifecycle().SetOnStarted(func() {
			picker.Show()
		})

	default:
		return fmt.Errorf("unknown dialog kind %q", req.Kind)
	}

	window.Show()
	fyneApp.Run()
	return nil
}

func pathFromURI(uri fyne.URI) (string, error) {
	if uri == nil {
		return "", errors.New(errNoDisplayMsg)
	}
	scheme := strings.ToLower(uri.Scheme())
	if scheme != "" && scheme != "file" {
		return "", fmt.Errorf("unsupported URI scheme %q", uri.Scheme())
	}
	path := uri.Path()
	if path == "" {
		return "", fmt.Errorf("selected URI %q has no local path", uri.String())
	}
	if runtime.GOOS == "windows" && len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return filepath.Clean(path), nil
}
