//go:build linux || windows || (darwin && cgo)

package tray

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"fyne.io/systray"

	"flitzdrop/internal/config"
	"flitzdrop/internal/daemon"
	"flitzdrop/internal/discovery"
	"flitzdrop/internal/install"
	"flitzdrop/internal/sendflow"
	"flitzdrop/internal/ui"
)

// Run starts the receiver daemon and displays the FlitzDrop system tray. It
// blocks until the user chooses Quit or the supplied context is canceled.
func Run(ctx context.Context, icon []byte, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}

	if flitzDropAlreadyRunning() {
		fmt.Fprintln(out, "FlitzDrop is already running in the system tray.")
		_ = ui.ShowInfo("FlitzDrop", "FlitzDrop is already running in the system tray.")
		return nil
	}

	cfg, instance, err := startDaemon()
	if err != nil {
		if flitzDropAlreadyRunning() {
			fmt.Fprintln(out, "FlitzDrop is already running in the system tray.")
			_ = ui.ShowInfo("FlitzDrop", "FlitzDrop is already running in the system tray.")
			return nil
		}
		return err
	}

	fmt.Fprintf(out, "FlitzDrop started as %q on HTTP port %d.\n", cfg.Nickname, instance.Port())
	fmt.Fprintf(out, "Receiving files in: %s\n", instance.DownloadsDir())

	// Keep Wi-Fi ARP caches warm using pure-TCP discovery every 5 seconds (zero UDP)
	// so peers always see each other regardless of startup order.
	bgCtx, bgCancel := context.WithCancel(ctx)
	defer bgCancel()
	go func() {
		_, _ = discovery.DiscoverPeers(4 * time.Second)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-bgCtx.Done():
				return
			case <-ticker.C:
				_, _ = discovery.DiscoverPeers(4 * time.Second)
			}
		}
	}()

	var shutdownOnce sync.Once
	shutdown := func() {
		shutdownOnce.Do(func() {
			shutdownDaemon(instance)
		})
	}

	exit := make(chan struct{})
	var exitOnce sync.Once

	onReady := func() {
		setupTray(cfg, instance, icon, out)
	}
	onExit := func() {
		shutdown()
		exitOnce.Do(func() { close(exit) })
	}

	signalCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		select {
		case <-signalCtx.Done():
			systray.Quit()
		case <-exit:
		}
	}()

	systray.Run(onReady, onExit)
	stop()
	shutdown()
	return nil
}

// flitzDropAlreadyRunning reports whether another FlitzDrop instance is
// already serving the standard discovery port on this machine.
func flitzDropAlreadyRunning() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	endpoint := fmt.Sprintf("http://127.0.0.1:%d%s", discovery.DefaultPort, discovery.InfoPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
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

func setupTray(cfg *config.Config, instance *daemon.Daemon, icon []byte, out io.Writer) {
	if len(icon) > 0 {
		systray.SetIcon(platformIcon(icon))
	}
	systray.SetTitle("FlitzDrop")
	systray.SetTooltip("FlitzDrop - " + cfg.Nickname)

	nicknameItem := systray.AddMenuItem("Device: "+cfg.Nickname, "Current device nickname")
	nicknameItem.Disable()
	systray.AddSeparator()

	sendItem := systray.AddMenuItem("Send File...", "Choose a file and send it to a nearby device")
	nearbyItem := systray.AddMenuItem("Nearby Devices", "Show active FlitzDrop devices on the local network")
	renameItem := systray.AddMenuItem("Rename Device", "Change this device's nickname")
	downloadsItem := systray.AddMenuItem("Open Downloads Folder", "Open the folder where received files are saved")
	startupItem := systray.AddMenuItemCheckbox("Start at Login", "Launch FlitzDrop automatically when you sign in", install.IsAutostartEnabled())
	systray.AddSeparator()
	quitItem := systray.AddMenuItem("Quit", "Quit FlitzDrop")

	var actionMu sync.Mutex
	runAction := func(action func()) {
		go func() {
			if !actionMu.TryLock() {
				return
			}
			defer actionMu.Unlock()
			action()
		}()
	}

	go func() {
		for range sendItem.ClickedCh {
			runAction(func() {
				path, err := ui.PickFile("Select a file to send")
				if err != nil {
					_ = ui.ShowError("FlitzDrop", "Could not open the file picker.\n"+err.Error())
					return
				}
				if path == "" {
					return
				}
				_ = sendflow.Interactive(path, sendflow.Options{
					Timeout: sendflow.DefaultTimeout,
					Out:     out,
					Notify:  true,
				})
			})
		}
	}()

	go func() {
		for range nearbyItem.ClickedCh {
			runAction(func() {
				peers, err := discovery.DiscoverPeers(sendflow.DefaultTimeout)
				if err != nil {
					_ = ui.ShowError("FlitzDrop", "Could not scan the local network.\n"+err.Error())
					return
				}
				_ = ui.ShowPeers("FlitzDrop - Nearby Devices", peers)
			})
		}
	}()

	go func() {
		for range renameItem.ClickedCh {
			runAction(func() {
				newName, ok, err := ui.PromptText("Rename FlitzDrop Device", "Device nickname:", cfg.Nickname)
				if err != nil {
					_ = ui.ShowError("FlitzDrop", "Could not open the rename dialog.\n"+err.Error())
					return
				}
				if !ok {
					return
				}
				newName = strings.TrimSpace(newName)
				if newName == "" {
					_ = ui.ShowError("FlitzDrop", "Device nickname cannot be empty.")
					return
				}
				if newName == cfg.Nickname {
					return
				}

				oldName := cfg.Nickname
				if err := instance.Rename(newName); err != nil {
					_ = ui.ShowError("FlitzDrop", "Could not update the device nickname.\n"+err.Error())
					return
				}
				if err := cfg.Rename(newName); err != nil {
					_ = instance.Rename(oldName)
					_ = ui.ShowError("FlitzDrop", "Could not save the new nickname.\n"+err.Error())
					return
				}

				nicknameItem.SetTitle("Device: " + newName)
				systray.SetTooltip("FlitzDrop - " + newName)
			})
		}
	}()

	go func() {
		for range downloadsItem.ClickedCh {
			runAction(func() {
				if err := ui.OpenFolder(instance.DownloadsDir()); err != nil {
					_ = ui.ShowError("FlitzDrop", "Could not open the Downloads folder.\n"+err.Error())
				}
			})
		}
	}()

	go func() {
		for range startupItem.ClickedCh {
			runAction(func() {
				if startupItem.Checked() {
					if err := install.DisableAutostart(); err != nil {
						_ = ui.ShowError("FlitzDrop", "Could not disable autostart.\n"+err.Error())
						return
					}
					startupItem.Uncheck()
					return
				}
				if err := install.EnableAutostart(); err != nil {
					_ = ui.ShowError("FlitzDrop", "Could not enable autostart.\n"+err.Error())
					return
				}
				startupItem.Check()
			})
		}
	}()

	go func() {
		for range systray.TrayOpenedCh {
			if install.IsAutostartEnabled() {
				startupItem.Check()
			} else {
				startupItem.Uncheck()
			}
		}
	}()

	go func() {
		for range quitItem.ClickedCh {
			systray.Quit()
		}
	}()
}
