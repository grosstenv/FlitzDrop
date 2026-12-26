package tray

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"flitzdrop/internal/config"
	"flitzdrop/internal/daemon"
	"flitzdrop/internal/ui"
)

func startDaemon() (*config.Config, *daemon.Daemon, error) {
	cfg, err := loadConfigForTray()
	if err != nil {
		return nil, nil, err
	}
	instance, err := daemon.Start(cfg.Nickname)
	if err != nil {
		return nil, nil, err
	}
	return cfg, instance, nil
}

// loadConfigForTray loads the saved configuration. On first launch it shows
// the native nickname prompt when a desktop session is available and falls
// back to the system hostname if the user cancels, leaves it blank, or no
// dialog can be displayed.
func loadConfigForTray() (*config.Config, error) {
	cfg, err := config.LoadExisting()
	if err == nil {
		return cfg, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	defaultName := config.DefaultNickname()
	name := defaultName
	if ui.Available() {
		entered, ok, promptErr := ui.PromptText(
			"Welcome to FlitzDrop",
			"Choose a device nickname for this computer:",
			defaultName,
		)
		if promptErr == nil && ok {
			if trimmed := strings.TrimSpace(entered); trimmed != "" {
				name = trimmed
			}
		}
	}
	return config.Create(name)
}

func shutdownDaemon(instance *daemon.Daemon) {
	if instance == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = instance.Shutdown(ctx)
}
