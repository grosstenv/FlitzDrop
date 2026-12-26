package tray

import (
	"context"
	"time"

	"flitzdrop/internal/config"
	"flitzdrop/internal/daemon"
)

func startDaemon() (*config.Config, *daemon.Daemon, error) {
	cfg, err := config.LoadOrCreateDefault()
	if err != nil {
		return nil, nil, err
	}
	instance, err := daemon.Start(cfg.Nickname)
	if err != nil {
		return nil, nil, err
	}
	return cfg, instance, nil
}

func shutdownDaemon(instance *daemon.Daemon) {
	if instance == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = instance.Shutdown(ctx)
}
