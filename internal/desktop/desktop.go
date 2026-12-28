// Package desktop implements the cross-platform Fyne desktop window and
// background system tray application for FlitzDrop.
package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	fynedesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"flitzdrop/internal/config"
	"flitzdrop/internal/daemon"
	"flitzdrop/internal/discovery"
	"flitzdrop/internal/install"
	"flitzdrop/internal/mobile"
	"flitzdrop/internal/security"
	"flitzdrop/internal/transfer"
	"flitzdrop/internal/ui"
	"flitzdrop/internal/update"
)

const (
	alreadyRunningMessage = "FlitzDrop is already running in the system tray."
	peerRowNameHeader     = "Name"
	peerRowIPHeader       = "IP"
	noPeerStatus          = "No nearby devices found. Click Refresh to scan again."
)

// Run starts the receiver daemon and displays the FlitzDrop desktop window and
// system tray. It blocks until the user chooses Quit, closes the process
// context, or receives an interrupt, and then shuts the daemon down cleanly.
func Run(ctx context.Context, icon []byte, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}

	if flitzDropAlreadyRunning() {
		fmt.Fprintln(out, alreadyRunningMessage)
		showAlreadyRunning()
		return nil
	}

	if !hasDisplay() {
		return errors.New("FlitzDrop requires a graphical desktop session")
	}
	installPINPrompt()

	cfg, err := config.LoadOrCreateDefault()
	if err != nil {
		return err
	}

	instance, err := daemon.StartWithConfig(cfg)
	if err != nil {
		if flitzDropAlreadyRunning() {
			fmt.Fprintln(out, alreadyRunningMessage)
			showAlreadyRunning()
			return nil
		}
		return err
	}

	fyneApp := app.NewWithID(appID)
	resource := appIcon(icon)
	fyneApp.SetIcon(resource)
	fyneApp.Settings().SetTheme(newDarkTheme())

	window := fyneApp.NewWindow("FlitzDrop - " + cfg.Nickname)
	window.SetIcon(resource)
	window.Resize(fyne.NewSize(820, 580))
	window.CenterOnScreen()

	uiState := newAppUI(fyneApp, window, cfg, instance, resource, out)
	uiState.build()
	instance.SetProgressHandler(func(progress transfer.Progress) {
		fyne.Do(func() {
			uiState.handleIncomingProgress(progress)
		})
	})

	window.SetCloseIntercept(func() {
		window.Hide()
	})

	window.SetOnDropped(func(_ fyne.Position, uris []fyne.URI) {
		uiState.handleDropped(uris)
	})

	if desk, ok := fyneApp.(fynedesktop.App); ok {
		desk.SetSystemTrayMenu(uiState.trayMenu())
		desk.SetSystemTrayIcon(resource)
	}

	fyneApp.Lifecycle().SetOnStarted(func() {
		uiState.refreshPeers()
	})

	signalCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-signalCtx.Done()
		fyne.Do(uiState.quit)
	}()

	fmt.Fprintf(out, "FlitzDrop started as %q on HTTPS port %d.\n", cfg.Nickname, instance.Port())
	fmt.Fprintf(out, "Receiving files in: %s\n", instance.DownloadsDir())

	window.Show()
	fyneApp.Run()

	stop()
	uiState.shutdown()
	return nil
}

type appUI struct {
	app      fyne.App
	window   fyne.Window
	cfg      *config.Config
	daemon   *daemon.Daemon
	icon     fyne.Resource
	out      io.Writer
	shutOnce sync.Once

	peers        []discovery.Peer
	selectedPeer *discovery.Peer
	selectedID   int
	scanning     bool
	list         *widget.List

	scanLabel      *widget.Label
	refreshButton  *widget.Button
	nicknameLabel  *widget.Label
	nicknameEntry  *widget.Entry
	textEntry      *widget.Entry
	statusBanner   *fyne.Container
	statusLabel    *widget.Label
	progress       *widget.ProgressBarInfinite
	transferBar    *widget.ProgressBar
	transferDetail *widget.Label

	sendMu sync.Mutex
}

func newAppUI(fyneApp fyne.App, window fyne.Window, cfg *config.Config, instance *daemon.Daemon, resource fyne.Resource, out io.Writer) *appUI {
	return &appUI{
		app:        fyneApp,
		window:     window,
		cfg:        cfg,
		daemon:     instance,
		icon:       resource,
		out:        out,
		selectedID: -1,
	}
}

func (d *appUI) build() {
	title := widget.NewLabelWithStyle("FlitzDrop", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	updateButton := widget.NewButton("Check for Updates", func() {
		d.checkForUpdates()
	})
	titleRow := container.NewBorder(nil, nil, title, updateButton)

	d.nicknameLabel = widget.NewLabelWithStyle("Device: "+d.cfg.Nickname, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	d.nicknameEntry = widget.NewEntry()
	d.nicknameEntry.SetPlaceHolder("Device nickname")
	d.nicknameEntry.SetText(d.cfg.Nickname)
	d.nicknameEntry.OnSubmitted = func(value string) {
		d.applyRename(value)
	}
	renameButton := widget.NewButton("Rename", func() {
		d.applyRename(d.nicknameEntry.Text)
	})
	nicknameRow := container.NewBorder(nil, nil, d.nicknameLabel, renameButton, d.nicknameEntry)

	listeningLabel := widget.NewLabel(fmt.Sprintf("Local address: %s", localAddressSummary(d.daemon.Port())))
	listeningLabel.Wrapping = fyne.TextWrapWord

	d.refreshButton = widget.NewButton("Refresh", func() {
		d.refreshPeers()
	})
	openDownloadsButton := widget.NewButton("Open Downloads", func() {
		d.openDownloads()
	})
	mobileButton := widget.NewButton("Mobile Transfer (QR)", func() {
		d.showMobileTransferQR()
	})
	startupCheck := widget.NewCheck("Start at Login", nil)
	startupCheck.SetChecked(install.IsAutostartEnabled())
	startupCheck.OnChanged = func(checked bool) {
		d.setAutostart(startupCheck, checked)
	}
	actions := container.NewHBox(d.refreshButton, openDownloadsButton, mobileButton, layout.NewSpacer(), startupCheck)

	d.textEntry = widget.NewEntry()
	d.textEntry.SetPlaceHolder("Type or paste a message or link for the selected device...")
	sendTextButton := widget.NewButton("Send Text", func() {
		d.sendTextToSelected(d.textEntry.Text)
	})
	sendClipboardButton := widget.NewButton("Send Clipboard", func() {
		d.sendClipboardToSelected()
	})
	textRow := container.NewBorder(nil, nil, nil, container.NewHBox(sendTextButton, sendClipboardButton), d.textEntry)

	header := container.NewVBox(
		titleRow,
		nicknameRow,
		listeningLabel,
		actions,
		textRow,
		widget.NewSeparator(),
	)

	d.scanLabel = widget.NewLabel("Not scanned yet.")
	sectionTitle := widget.NewLabelWithStyle("Nearby Devices", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	sectionRow := container.NewBorder(nil, nil, sectionTitle, d.scanLabel)
	columnHeader := container.NewBorder(
		nil,
		nil,
		widget.NewLabelWithStyle(peerRowNameHeader, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewLabelWithStyle(peerRowIPHeader, fyne.TextAlignTrailing, fyne.TextStyle{Bold: true}),
	)
	header.Add(sectionRow)
	header.Add(columnHeader)
	header.Add(widget.NewSeparator())

	d.list = widget.NewList(
		func() int {
			return len(d.peers)
		},
		func() fyne.CanvasObject {
			return newPeerRow(
				func(id int) {
					if id >= 0 && id < len(d.peers) {
						d.list.Select(id)
					}
				},
				func(peer discovery.Peer, id int, ev *fyne.PointEvent) {
					d.showPeerMenu(peer, id, ev)
				},
			)
		},
		func(id widget.ListItemID, object fyne.CanvasObject) {
			row, ok := object.(*peerRow)
			if !ok || id < 0 || int(id) >= len(d.peers) {
				return
			}
			row.setPeer(int(id), d.peers[id])
		},
	)
	d.list.OnSelected = func(id widget.ListItemID) {
		if id < 0 || int(id) >= len(d.peers) {
			return
		}
		selected := d.peers[id]
		d.selectedPeer = &selected
		d.selectedID = int(id)
	}
	d.list.OnUnselected = func(id widget.ListItemID) {
		if int(id) == d.selectedID {
			d.selectedPeer = nil
			d.selectedID = -1
		}
	}

	d.statusLabel = widget.NewLabel("")
	d.statusLabel.Wrapping = fyne.TextWrapWord
	d.progress = widget.NewProgressBarInfinite()
	d.progress.Hide()
	d.transferBar = widget.NewProgressBar()
	d.transferBar.Hide()
	d.transferDetail = widget.NewLabel("")
	d.transferDetail.Hide()
	d.statusBanner = container.NewVBox(widget.NewSeparator(), d.statusLabel, d.progress, d.transferBar, d.transferDetail)
	d.setBanner("Ready. Right-click a nearby device to send a file or folder, or drag and drop onto this window.", false, false)

	d.window.SetContent(container.NewBorder(header, d.statusBanner, nil, nil, d.list))
}

func (d *appUI) trayMenu() *fyne.Menu {
	return fyne.NewMenu("FlitzDrop",
		fyne.NewMenuItem("Open FlitzDrop", func() {
			d.showWindow()
		}),
		fyne.NewMenuItem("Nearby Devices", func() {
			d.showWindow()
			d.refreshPeers()
		}),
		fyne.NewMenuItem("Open Downloads Folder", func() {
			d.openDownloads()
		}),
		fyne.NewMenuItem("Check for Updates", func() {
			d.checkForUpdates()
		}),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Quit", func() {
			d.quit()
		}),
	)
}

func (d *appUI) showWindow() {
	if d.window == nil {
		return
	}
	d.window.Show()
	d.window.RequestFocus()
}

func (d *appUI) openDownloads() {
	if err := ui.OpenFolder(d.daemon.DownloadsDir()); err != nil {
		d.setBanner("Could not open the Downloads folder: "+err.Error(), false, true)
	}
}

func (d *appUI) applyRename(raw string) {
	newName := strings.TrimSpace(raw)
	if newName == "" {
		d.setBanner("Device nickname cannot be empty.", false, true)
		return
	}
	if newName == d.cfg.Nickname {
		d.nicknameEntry.SetText(newName)
		return
	}

	oldName := d.cfg.Nickname
	if err := d.daemon.Rename(newName); err != nil {
		d.setBanner("Could not update the device nickname: "+err.Error(), false, true)
		return
	}
	if err := d.cfg.Rename(newName); err != nil {
		_ = d.daemon.Rename(oldName)
		d.setBanner("Could not save the new device nickname: "+err.Error(), false, true)
		return
	}

	d.nicknameLabel.SetText("Device: " + newName)
	d.nicknameEntry.SetText(newName)
	d.window.SetTitle("FlitzDrop - " + newName)
	d.setBanner(fmt.Sprintf("Device nickname changed to %q.", newName), false, false)
}

func (d *appUI) setAutostart(check *widget.Check, enabled bool) {
	var err error
	if enabled {
		err = install.EnableAutostart()
	} else {
		err = install.DisableAutostart()
	}
	if err != nil {
		check.OnChanged = nil
		check.SetChecked(!enabled)
		check.OnChanged = func(checked bool) {
			d.setAutostart(check, checked)
		}
		d.setBanner("Could not update Start at Login: "+err.Error(), false, true)
		return
	}
	if enabled {
		d.setBanner("Start at Login enabled.", false, false)
	} else {
		d.setBanner("Start at Login disabled.", false, false)
	}
}

func (d *appUI) refreshPeers() {
	if d.scanning {
		return
	}
	d.scanning = true
	d.refreshButton.Disable()
	d.scanLabel.SetText("Scanning nearby devices...")
	d.scanLabel.Refresh()

	go func() {
		peers, err := discovery.DiscoverPeers(discovery.DefaultTimeout)
		fyne.Do(func() {
			d.scanning = false
			d.refreshButton.Enable()
			if err != nil {
				d.scanLabel.SetText("Scan failed: " + err.Error())
				d.scanLabel.Refresh()
				return
			}

			d.peers = peers
			d.selectedPeer = nil
			d.selectedID = -1
			d.list.UnselectAll()
			d.list.Refresh()

			if len(peers) == 0 {
				d.scanLabel.SetText(noPeerStatus)
			} else if len(peers) == 1 {
				d.scanLabel.SetText("1 device found.")
			} else {
				d.scanLabel.SetText(fmt.Sprintf("%d devices found.", len(peers)))
			}
			d.scanLabel.Refresh()
		})
	}()
}

func (d *appUI) showPeerMenu(peer discovery.Peer, id int, ev *fyne.PointEvent) {
	if id >= 0 && id < len(d.peers) {
		d.list.Select(id)
	}
	if ev == nil || d.window == nil || d.window.Canvas() == nil {
		return
	}
	menu := fyne.NewMenu("",
		fyne.NewMenuItem("Send File...", func() {
			d.pickFile(peer)
		}),
		fyne.NewMenuItem("Send Folder...", func() {
			d.pickFolder(peer)
		}),
	)
	canvas := fyne.CurrentApp().Driver().CanvasForObject(d.window.Canvas().Content())
	if canvas == nil {
		canvas = d.window.Canvas()
	}
	widget.ShowPopUpMenuAtPosition(menu, canvas, ev.AbsolutePosition)
}

func (d *appUI) pickFile(peer discovery.Peer) {
	picker := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
		if err != nil {
			d.setBanner("Could not open the file picker: "+err.Error(), false, true)
			return
		}
		if reader == nil {
			return
		}
		uri := reader.URI()
		if closeErr := reader.Close(); closeErr != nil {
			d.setBanner("Could not close the selected file: "+closeErr.Error(), false, true)
			return
		}
		path, err := localPathFromURI(uri)
		if err != nil {
			d.setBanner(err.Error(), false, true)
			return
		}
		d.startSend(peer, []string{path})
	}, d.window)
	picker.Show()
}

func (d *appUI) pickFolder(peer discovery.Peer) {
	picker := dialog.NewFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil {
			d.setBanner("Could not open the folder picker: "+err.Error(), false, true)
			return
		}
		if uri == nil {
			return
		}
		path, err := localPathFromURI(uri)
		if err != nil {
			d.setBanner(err.Error(), false, true)
			return
		}
		d.startSend(peer, []string{path})
	}, d.window)
	picker.Show()
}

func (d *appUI) handleDropped(uris []fyne.URI) {
	if len(uris) == 0 {
		return
	}
	if d.selectedPeer == nil {
		d.setBanner("Select a nearby device in the list before dropping files or folders.", false, true)
		return
	}
	target := *d.selectedPeer
	paths := make([]string, 0, len(uris))
	for _, uri := range uris {
		path, err := localPathFromURI(uri)
		if err != nil {
			d.setBanner(err.Error(), false, true)
			return
		}
		paths = append(paths, path)
	}
	d.startSend(target, paths)
}

func (d *appUI) showMobileTransferQR() {
	addresses := localIPv4Addresses()
	if len(addresses) == 0 {
		d.setBanner("No local network IPv4 address was found for mobile transfers.", false, true)
		return
	}
	token, err := d.daemon.CreateMobileDropSession(transfer.DefaultDropTokenTTL)
	if err != nil {
		d.setBanner("Could not start a mobile transfer session: "+err.Error(), false, true)
		return
	}
	dropURL := mobile.DropURL(addresses[0], d.daemon.Port(), token)
	qrPNG, err := mobile.QRCodePNG(dropURL, 300)
	if err != nil {
		d.setBanner("Could not generate QR code: "+err.Error(), false, true)
		return
	}

	qrImage := canvas.NewImageFromResource(fyne.NewStaticResource("flitzdrop-mobile-qr.png", qrPNG))
	qrImage.FillMode = canvas.ImageFillContain
	qrImage.SetMinSize(fyne.NewSize(300, 300))
	linkEntry := widget.NewEntry()
	linkEntry.SetText(dropURL)
	note := widget.NewLabel(fmt.Sprintf(
		"Scan this QR code with your phone camera to open the mobile dropzone. Uploads stream directly to %s. "+
			"The link expires in %d minutes; accept the browser's self-signed certificate warning on your local network.",
		d.daemon.DownloadsDir(),
		int(transfer.DefaultDropTokenTTL.Minutes()),
	))
	note.Wrapping = fyne.TextWrapWord
	copyButton := widget.NewButton("Copy Link", func() {
		d.app.Clipboard().SetContent(dropURL)
		d.setBanner("Mobile transfer link copied to clipboard.", false, false)
	})
	content := container.NewPadded(container.NewVBox(
		container.NewCenter(qrImage),
		linkEntry,
		note,
		container.NewHBox(layout.NewSpacer(), copyButton),
	))
	content.Resize(fyne.NewSize(440, 500))
	dialog.NewCustom("Mobile Transfer (QR)", "Close", content, d.window).Show()
}

func (d *appUI) checkForUpdates() {
	d.setBanner("Checking GitHub Releases for updates...", true, false)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		result, err := update.Check(ctx, update.CurrentVersion)
		fyne.Do(func() {
			if err != nil {
				d.setBanner("Update check failed: "+err.Error(), false, true)
				return
			}
			if !result.UpdateAvailable {
				d.setBanner(fmt.Sprintf("FlitzDrop %s is up to date (latest release: %s).", result.CurrentVersion, result.LatestVersion), false, false)
				return
			}
			d.setBanner(fmt.Sprintf("Update available: %s -> %s", result.CurrentVersion, result.LatestVersion), false, false)
			d.showUpdateDialog(result)
		})
	}()
}

func (d *appUI) showUpdateDialog(result update.Result) {
	heading := widget.NewLabelWithStyle(
		fmt.Sprintf("FlitzDrop %s is available (you have %s).", result.LatestVersion, result.CurrentVersion),
		fyne.TextAlignLeading, fyne.TextStyle{Bold: true},
	)
	heading.Wrapping = fyne.TextWrapWord
	notes := widget.NewLabel(result.Release.Notes)
	notes.Wrapping = fyne.TextWrapWord
	scroll := container.NewVScroll(container.NewPadded(notes))
	scroll.SetMinSize(fyne.NewSize(540, 280))

	content := container.NewVBox(
		heading,
		widget.NewLabel("Release notes:"),
		scroll,
		widget.NewLabel("FlitzDrop never downloads or replaces the running executable automatically. Open the GitHub release page to download the update yourself."),
	)
	updateDialog := dialog.NewCustomWithoutButtons("Update Available", content, d.window)
	releaseURL := strings.TrimSpace(result.Release.URL)
	if releaseURL == "" {
		releaseURL = update.ReleasesPage
	}
	openButton := widget.NewButton("Open Release Page", func() {
		if err := ui.OpenURL(releaseURL); err != nil {
			d.setBanner("Could not open the release page: "+err.Error(), false, true)
			return
		}
		updateDialog.Hide()
	})
	openButton.Importance = widget.HighImportance
	laterButton := widget.NewButton("Later", func() {
		updateDialog.Hide()
	})
	updateDialog.SetButtons([]fyne.CanvasObject{laterButton, openButton})
	updateDialog.Resize(fyne.NewSize(600, 480))
	updateDialog.Show()
}

func (d *appUI) sendTextToSelected(raw string) {
	message := strings.TrimSpace(raw)
	if message == "" {
		d.setBanner("Type a message or link before sending.", false, true)
		return
	}
	target := d.selectedPeerForAction()
	if target == nil {
		return
	}
	if !d.sendMu.TryLock() {
		d.setBanner("Another transfer is already in progress.", false, true)
		return
	}
	d.setBanner(fmt.Sprintf("Sending text to %s (%s)...", target.Name, target.IP), true, false)
	go func() {
		defer d.sendMu.Unlock()
		result, err := transfer.SendText(*target, message)
		fyne.Do(func() {
			if err != nil {
				d.setBanner("Send failed: "+err.Error(), false, true)
				return
			}
			d.textEntry.SetText("")
			d.setBanner(result, false, false)
		})
	}()
}

func (d *appUI) sendClipboardToSelected() {
	target := d.selectedPeerForAction()
	if target == nil {
		return
	}
	if !d.sendMu.TryLock() {
		d.setBanner("Another transfer is already in progress.", false, true)
		return
	}
	d.setBanner(fmt.Sprintf("Sending clipboard to %s (%s)...", target.Name, target.IP), true, false)
	go func() {
		defer d.sendMu.Unlock()
		result, err := transfer.SendClipboard(*target)
		fyne.Do(func() {
			if err != nil {
				d.setBanner("Send failed: "+err.Error(), false, true)
				return
			}
			d.setBanner(result, false, false)
		})
	}()
}

func (d *appUI) selectedPeerForAction() *discovery.Peer {
	if d.selectedPeer == nil {
		d.setBanner("Select a nearby device in the list first.", false, true)
		return nil
	}
	target := *d.selectedPeer
	return &target
}

func installPINPrompt() {
	transfer.SetDefaultPINPrompt(func(req transfer.PINRequest) (string, error) {
		if !ui.Available() {
			return transfer.ReadPINFromStdin(req)
		}
		prompt := fmt.Sprintf("Enter the 4-digit PIN shown on %s:", req.PeerName)
		value, ok, err := ui.PromptText("FlitzDrop Pairing", prompt, "")
		if err != nil {
			return "", err
		}
		if !ok {
			return "", errors.New("pairing canceled")
		}
		return strings.TrimSpace(value), nil
	})
}

func (d *appUI) startSend(target discovery.Peer, paths []string) {
	if len(paths) == 0 {
		return
	}
	if !d.sendMu.TryLock() {
		d.setBanner("Another transfer is already in progress.", false, true)
		return
	}

	label := describePaths(paths)
	d.setBanner(fmt.Sprintf("Sending %s to %s (%s)...", label, target.Name, target.IP), true, false)

	go func() {
		defer d.sendMu.Unlock()

		progress := func(p transfer.Progress) {
			fyne.Do(func() {
				d.updateTransferProgress(p)
			})
		}
		message, sendErr := transfer.SendPaths(target, paths, transfer.Options{Progress: progress})

		fyne.Do(func() {
			if sendErr != nil {
				d.setBanner("Send failed: "+sendErr.Error(), false, true)
				return
			}
			if len(paths) == 1 {
				d.setBanner(fmt.Sprintf("Sent %s to %s: %s", filepath.Base(paths[0]), target.Name, message), false, false)
				return
			}
			d.setBanner(fmt.Sprintf("Sent %d items to %s: %s", len(paths), target.Name, message), false, false)
		})
	}()
}

func describePaths(paths []string) string {
	if len(paths) == 1 {
		return filepath.Base(paths[0])
	}
	return fmt.Sprintf("%d items", len(paths))
}

func (d *appUI) setBanner(message string, busy, isError bool) {
	d.statusLabel.SetText(message)
	if isError {
		d.statusLabel.Importance = widget.DangerImportance
	} else {
		d.statusLabel.Importance = widget.MediumImportance
	}
	d.statusLabel.Refresh()

	d.transferBar.Hide()
	d.transferBar.SetValue(0)
	d.transferDetail.Hide()
	d.transferDetail.SetText("")
	if busy {
		d.progress.Show()
		d.progress.Start()
		d.progress.Refresh()
	} else {
		d.progress.Stop()
		d.progress.Hide()
	}
	d.statusBanner.Show()
	d.statusBanner.Refresh()
}

func (d *appUI) updateTransferProgress(p transfer.Progress) {
	d.progress.Stop()
	d.progress.Hide()
	percent := p.Percent / 100
	if percent < 0 {
		percent = 0
	}
	if percent > 1 {
		percent = 1
	}
	d.transferBar.SetValue(percent)
	d.transferBar.Show()
	d.transferDetail.SetText(formatProgressDetail(p))
	d.transferDetail.Show()
	d.statusBanner.Show()
	d.transferBar.Refresh()
	d.transferDetail.Refresh()
	d.statusBanner.Refresh()
}

func (d *appUI) handleIncomingProgress(p transfer.Progress) {
	if !d.sendMu.TryLock() {
		return
	}
	d.sendMu.Unlock()
	d.updateTransferProgress(p)
}

func formatProgressDetail(p transfer.Progress) string {
	speedMBps := p.SpeedBytesPerSec / (1024 * 1024)
	eta := "--"
	if p.ETA > 0 {
		totalSeconds := int(p.ETA.Seconds() + 0.5)
		if totalSeconds >= 3600 {
			eta = fmt.Sprintf("%d:%02d:%02d", totalSeconds/3600, (totalSeconds%3600)/60, totalSeconds%60)
		} else {
			eta = fmt.Sprintf("%02d:%02d", totalSeconds/60, totalSeconds%60)
		}
	}
	phase := p.Phase
	if strings.TrimSpace(phase) == "" {
		phase = "Transfer"
	}
	return fmt.Sprintf("%s  |  %.0f%%  |  %.2f MB/s  |  ETA %s", phase, p.Percent, speedMBps, eta)
}

func (d *appUI) quit() {
	d.shutdown()
	if d.app != nil {
		d.app.Quit()
	}
}

func (d *appUI) shutdown() {
	d.shutOnce.Do(func() {
		if d.daemon == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = d.daemon.Shutdown(ctx)
	})
}

func localPathFromURI(uri fyne.URI) (string, error) {
	if uri == nil {
		return "", errors.New("no file or folder was selected")
	}
	if scheme := strings.ToLower(uri.Scheme()); scheme != "" && scheme != "file" {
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

func localAddressSummary(port int) string {
	addresses := localIPv4Addresses()
	if len(addresses) == 0 {
		return "0.0.0.0:" + strconv.Itoa(port)
	}
	parts := make([]string, 0, len(addresses))
	for _, ip := range addresses {
		parts = append(parts, net.JoinHostPort(ip, strconv.Itoa(port)))
	}
	return strings.Join(parts, ", ")
}

func localIPv4Addresses() []string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch value := addr.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			default:
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsUnspecified() || ip4.IsMulticast() {
				continue
			}
			seen[ip4.String()] = struct{}{}
		}
	}
	addresses := make([]string, 0, len(seen))
	for ip := range seen {
		addresses = append(addresses, ip)
	}
	sort.Slice(addresses, func(i, j int) bool {
		return ipSortKey(addresses[i]) < ipSortKey(addresses[j])
	})
	return addresses
}

func ipSortKey(address string) string {
	ip := net.ParseIP(address).To4()
	if ip == nil {
		return address
	}
	privateRank := 2
	switch {
	case ip[0] == 192 && ip[1] == 168:
		privateRank = 0
	case ip[0] == 10:
		privateRank = 1
	}
	return fmt.Sprintf("%d-%03d-%03d-%03d-%03d", privateRank, ip[0], ip[1], ip[2], ip[3])
}

func hasDisplay() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	return strings.TrimSpace(os.Getenv("DISPLAY")) != "" ||
		strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
}

func flitzDropAlreadyRunning() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	endpoint := fmt.Sprintf("https://127.0.0.1:%d%s", discovery.DefaultPort, discovery.InfoPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false
	}
	client := &http.Client{Transport: &http.Transport{
		Proxy:             nil,
		TLSClientConfig:   security.DiscoveryTLSConfig(),
		DisableKeepAlives: true,
	}}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}

	var info discovery.Info
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&info); err != nil {
		return false
	}
	return strings.TrimSpace(info.Nickname) != ""
}

// showAlreadyRunning displays a native Fyne information dialog when a desktop
// session is available. Headless launches already printed a message and return
// cleanly without creating a window.
func showAlreadyRunning() {
	if !hasDisplay() {
		return
	}

	fyneApp := app.NewWithID(appID)
	fyneApp.SetIcon(appIcon(nil))
	fyneApp.Settings().SetTheme(newDarkTheme())

	window := fyneApp.NewWindow("FlitzDrop")
	window.SetIcon(appIcon(nil))
	window.Resize(fyne.NewSize(460, 190))
	window.SetContent(container.NewCenter(container.NewVBox(
		widget.NewLabelWithStyle("FlitzDrop is already running.", fyne.TextAlignCenter, fyne.TextStyle{Bold: true}),
		widget.NewLabel("The receiver is active in the background. Look for the FlitzDrop icon in your system tray."),
		widget.NewButton("Close", fyneApp.Quit),
	)))
	window.SetCloseIntercept(fyneApp.Quit)

	info := dialog.NewInformation("FlitzDrop", alreadyRunningMessage, window)
	info.SetOnClosed(fyneApp.Quit)
	fyneApp.Lifecycle().SetOnStarted(func() {
		info.Show()
	})
	window.CenterOnScreen()
	window.Show()
	fyneApp.Run()
}

// peerRow is a custom list row that implements both Fyne's SecondaryTappable
// interface (TappedSecondary) and the SecondaryTapped alias used by FlitzDrop.
type peerRow struct {
	widget.BaseWidget

	id        int
	peer      discovery.Peer
	nameLabel *widget.Label
	ipLabel   *widget.Label
	onSelect  func(int)
	onContext func(discovery.Peer, int, *fyne.PointEvent)
}

var (
	_ fyne.Widget            = (*peerRow)(nil)
	_ fyne.Tappable          = (*peerRow)(nil)
	_ fyne.SecondaryTappable = (*peerRow)(nil)
)

type secondaryTappedAlias interface {
	SecondaryTapped(*fyne.PointEvent)
}

var _ secondaryTappedAlias = (*peerRow)(nil)

func newPeerRow(onSelect func(int), onContext func(discovery.Peer, int, *fyne.PointEvent)) *peerRow {
	row := &peerRow{
		onSelect:  onSelect,
		onContext: onContext,
		nameLabel: widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		ipLabel:   widget.NewLabelWithStyle("", fyne.TextAlignTrailing, fyne.TextStyle{Monospace: true}),
	}
	row.ExtendBaseWidget(row)
	return row
}

// Tapped selects the peer row with the primary mouse button.
func (r *peerRow) Tapped(*fyne.PointEvent) {
	if r.onSelect != nil {
		r.onSelect(r.id)
	}
}

func (r *peerRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewBorder(nil, nil, r.nameLabel, r.ipLabel))
}

func (r *peerRow) setPeer(id int, peer discovery.Peer) {
	r.id = id
	r.peer = peer
	r.nameLabel.SetText(peer.Name)
	r.ipLabel.SetText(peer.IP)
}

// TappedSecondary is Fyne's secondary (right-click) tap callback.
func (r *peerRow) TappedSecondary(ev *fyne.PointEvent) {
	if r.onContext != nil {
		r.onContext(r.peer, r.id, ev)
	}
}

// SecondaryTapped is provided as the matching named alias so both callback
// spellings are available on the peer widget.
func (r *peerRow) SecondaryTapped(ev *fyne.PointEvent) {
	r.TappedSecondary(ev)
}
