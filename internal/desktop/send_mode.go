package desktop

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"flitzdrop/internal/discovery"
	"flitzdrop/internal/transfer"
)

// RunSendWindow opens the main Fyne dark-theme peer picker window for a file or
// folder invoked from the OS file-manager right-click menu.
func RunSendWindow(ctx context.Context, icon []byte, localPath string, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}
	if !hasDisplay() {
		return fmt.Errorf("graphical desktop session required")
	}
	installPINPrompt()

	absPath, err := filepath.Abs(localPath)
	if err != nil {
		return err
	}
	baseName := filepath.Base(absPath)

	fyneApp := app.NewWithID(appID + ".send")
	resource := appIcon(icon)
	fyneApp.SetIcon(resource)
	fyneApp.Settings().SetTheme(newDarkTheme())

	w := fyneApp.NewWindow("FlitzDrop — Send " + baseName)
	w.SetIcon(resource)
	w.Resize(fyne.NewSize(560, 440))
	w.CenterOnScreen()

	statusLabel := widget.NewLabel("Scanning local network for nearby devices...")
	progressBar := widget.NewProgressBar()
	progressBar.Hide()
	progressDetail := widget.NewLabel("")
	progressDetail.Hide()
	var peers []discovery.Peer

	list := widget.NewList(
		func() int { return len(peers) },
		func() fyne.CanvasObject {
			return container.NewBorder(
				nil, nil,
				widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
				widget.NewLabelWithStyle("", fyne.TextAlignTrailing, fyne.TextStyle{Monospace: true}),
			)
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < 0 || id >= len(peers) {
				return
			}
			box := obj.(*fyne.Container)
			box.Objects[0].(*widget.Label).SetText(peers[id].Name)
			box.Objects[1].(*widget.Label).SetText(peers[id].IP)
		},
	)

	var sending bool
	sendToPeer := func(target discovery.Peer) {
		if sending {
			return
		}
		sending = true
		statusLabel.SetText(fmt.Sprintf("Sending %q to %s (%s)...", baseName, target.Name, target.IP))
		progressBar.Show()
		progressBar.SetValue(0)
		progressDetail.Show()
		progressDetail.SetText("")
		go func() {
			msg, sendErr := transfer.SendWithOptions(target, absPath, transfer.Options{
				Progress: func(p transfer.Progress) {
					fyne.Do(func() {
						progressBar.SetValue(p.Percent / 100)
						progressDetail.SetText(formatProgressDetail(p))
					})
				},
			})
			fyne.Do(func() {
				sending = false
				progressBar.Hide()
				progressDetail.Hide()
				if sendErr != nil {
					statusLabel.SetText("Send failed: " + sendErr.Error())
					dialog.ShowError(sendErr, w)
					return
				}
				statusLabel.SetText(fmt.Sprintf("Sent %q to %s: %s", baseName, target.Name, msg))
				info := dialog.NewInformation("FlitzDrop", fmt.Sprintf("Sent %q to %s.", baseName, target.Name), w)
				info.SetOnClosed(fyneApp.Quit)
				info.Show()
			})
		}()
	}

	list.OnSelected = func(id widget.ListItemID) {
		list.Unselect(id)
		if id >= 0 && id < len(peers) {
			sendToPeer(peers[id])
		}
	}

	refresh := func() {
		statusLabel.SetText("Scanning local network...")
		go func() {
			found, scanErr := discovery.DiscoverPeers(discovery.DefaultTimeout)
			fyne.Do(func() {
				if scanErr != nil {
					statusLabel.SetText("Scan error: " + scanErr.Error())
					return
				}
				peers = found
				list.Refresh()
				if len(peers) == 0 {
					statusLabel.SetText("No nearby devices found. Click Refresh to try again.")
				} else {
					statusLabel.SetText(fmt.Sprintf("Click a device below to send %q:", baseName))
				}
			})
		}()
	}

	header := container.NewBorder(
		nil, nil,
		widget.NewLabelWithStyle("Send: "+baseName, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewButton("Refresh", refresh),
	)

	w.SetContent(container.NewBorder(
		container.NewVBox(header, widget.NewSeparator(), statusLabel, progressBar, progressDetail),
		container.NewBorder(nil, nil, nil, widget.NewButton("Cancel", fyneApp.Quit)),
		nil, nil,
		list,
	))

	fyneApp.Lifecycle().SetOnStarted(refresh)
	w.ShowAndRun()
	return nil
}
