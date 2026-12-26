package daemon

import (
	"context"
	"errors"
	"strings"
	"sync"

	"flitzdrop/internal/transfer"
)

// Daemon bundles the transfer server and the active device nickname.
type Daemon struct {
	mu       sync.Mutex
	server   *transfer.Server
	nickname string
	port     int
}

// Start binds the transfer server and exposes the device on the local network
// using the supplied nickname.
func Start(nickname string) (*Daemon, error) {
	nickname = strings.TrimSpace(nickname)
	if nickname == "" {
		return nil, errors.New("device nickname cannot be empty")
	}

	server, err := transfer.NewServer()
	if err != nil {
		return nil, err
	}
	server.SetNickname(nickname)
	port, err := server.Start()
	if err != nil {
		return nil, err
	}

	return &Daemon{
		server:   server,
		nickname: nickname,
		port:     port,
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

// Rename updates the nickname reported to discovering peers.
func (d *Daemon) Rename(nickname string) error {
	nickname = strings.TrimSpace(nickname)
	if nickname == "" {
		return errors.New("device nickname cannot be empty")
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.server.SetNickname(nickname)
	d.nickname = nickname
	return nil
}

// Shutdown gracefully stops the HTTP server.
func (d *Daemon) Shutdown(ctx context.Context) error {
	d.mu.Lock()
	server := d.server
	d.server = nil
	d.mu.Unlock()

	if server == nil {
		return nil
	}
	return server.Shutdown(ctx)
}
