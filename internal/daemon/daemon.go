// Package daemon owns the lifecycle of FlitzDrop's receiving HTTP server and
// mDNS advertisement.
package daemon

import (
	"context"
	"sync"
	"time"

	"flitzdrop/internal/discovery"
	"flitzdrop/internal/transfer"
)

// Daemon bundles the transfer server and the active mDNS broadcast.
type Daemon struct {
	mu          sync.Mutex
	server      *transfer.Server
	broadcaster *discovery.Broadcaster
	nickname    string
	port        int
}

// Start binds the transfer server and advertises the device on the local
// network using the supplied nickname.
func Start(nickname string) (*Daemon, error) {
	server, err := transfer.NewServer()
	if err != nil {
		return nil, err
	}
	port, err := server.Start()
	if err != nil {
		return nil, err
	}

	broadcaster, err := discovery.StartBroadcast(nickname, port)
	if err != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = server.Shutdown(shutdownCtx)
		cancel()
		return nil, err
	}

	return &Daemon{
		server:      server,
		broadcaster: broadcaster,
		nickname:    nickname,
		port:        port,
	}, nil
}

// Nickname returns the currently advertised device nickname.
func (d *Daemon) Nickname() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.nickname
}

// Port returns the HTTP port the receiver is listening on.
func (d *Daemon) Port() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.port
}

// DownloadsDir returns the folder where received files are saved.
func (d *Daemon) DownloadsDir() string {
	return d.server.DownloadsDir()
}

// Rename updates the mDNS advertisement to use the new nickname. The new
// broadcast is started before the old one is withdrawn so the device remains
// discoverable throughout the update.
func (d *Daemon) Rename(nickname string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	next, err := discovery.StartBroadcast(nickname, d.port)
	if err != nil {
		return err
	}
	previous := d.broadcaster
	d.broadcaster = next
	d.nickname = nickname
	if previous != nil {
		previous.Shutdown()
	}
	return nil
}

// Shutdown stops mDNS advertisement and gracefully stops the HTTP server.
func (d *Daemon) Shutdown(ctx context.Context) error {
	d.mu.Lock()
	broadcaster := d.broadcaster
	d.broadcaster = nil
	server := d.server
	d.mu.Unlock()

	if broadcaster != nil {
		broadcaster.Shutdown()
	}
	if server == nil {
		return nil
	}
	return server.Shutdown(ctx)
}
