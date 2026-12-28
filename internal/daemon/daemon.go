package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"flitzdrop/internal/config"
	"flitzdrop/internal/transfer"
	"flitzdrop/internal/ui"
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
	cfg, err := config.LoadOrCreateDefault()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Nickname) == "" {
		cfg.Nickname = nickname
	}
	return StartWithConfig(cfg)
}

// StartWithConfig starts the daemon using the supplied shared configuration so
// nickname changes and newly trusted peers persist to the same config file.
func StartWithConfig(cfg *config.Config) (*Daemon, error) {
	if cfg == nil {
		return nil, errors.New("config cannot be nil")
	}
	nickname := strings.TrimSpace(cfg.Nickname)
	if nickname == "" {
		return nil, errors.New("device nickname cannot be empty")
	}

	server, err := transfer.NewServerWithConfig(cfg)
	if err != nil {
		return nil, err
	}
	server.SetNickname(nickname)
	server.SetApprovalHandler(func(req transfer.ApprovalRequest) bool {
		if !ui.Available() {
			return false
		}
		message := fmt.Sprintf(
			"%s (%s) wants to send you files or text.\nDevice ID: %s\nCertificate fingerprint: %s",
			req.PeerName,
			req.RemoteAddr,
			req.DeviceID,
			req.Fingerprint,
		)
		accepted, err := ui.ConfirmPairing("FlitzDrop - Pairing Request", message, req.PIN)
		if err != nil {
			return false
		}
		return accepted
	})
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

// SetProgressHandler installs a callback for incoming transfer progress.
func (d *Daemon) SetProgressHandler(handler func(transfer.Progress)) {
	d.mu.Lock()
	server := d.server
	d.mu.Unlock()
	if server != nil {
		server.SetProgressHandler(handler)
	}
}

// CreateMobileDropSession creates a temporary token for the embedded mobile
// dropzone. The token can be used for multiple uploads until ttl expires.
func (d *Daemon) CreateMobileDropSession(ttl time.Duration) (string, error) {
	d.mu.Lock()
	server := d.server
	d.mu.Unlock()
	if server == nil {
		return "", errors.New("daemon is not running")
	}
	return server.CreateDropToken(ttl)
}

// RevokeMobileDropSession invalidates a mobile dropzone token.
func (d *Daemon) RevokeMobileDropSession(token string) {
	d.mu.Lock()
	server := d.server
	d.mu.Unlock()
	if server != nil {
		server.RevokeDropToken(token)
	}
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
