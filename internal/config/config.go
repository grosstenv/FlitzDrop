// Package config manages FlitzDrop's persistent device configuration.
package config

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const configFileName = "config.json"

// TrustedPeer is a previously approved peer device. Approval is bound to both
// the peer's stable device ID and the SHA-256 fingerprint of its TLS
// certificate, so a changed certificate requires pairing again.
type TrustedPeer struct {
	DeviceID    string `json:"device_id"`
	Name        string `json:"name,omitempty"`
	Fingerprint string `json:"fingerprint"`
	ApprovedAt  string `json:"approved_at,omitempty"`
}

// Config contains the persisted settings for this FlitzDrop device.
type Config struct {
	Nickname     string        `json:"nickname"`
	DeviceID     string        `json:"device_id,omitempty"`
	TrustedPeers []TrustedPeer `json:"trusted_peers,omitempty"`
	path         string
	mu           sync.RWMutex
}

// Dir returns the platform-specific FlitzDrop configuration directory.
func Dir() (string, error) {
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		if appData == "" {
			dir, err := os.UserConfigDir()
			if err != nil {
				return "", fmt.Errorf("determine AppData directory: %w", err)
			}
			appData = dir
		}
		return filepath.Join(appData, "FlitzDrop"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	return filepath.Join(home, ".config", "flitzdrop"), nil
}

// Path returns the platform-specific location of FlitzDrop's config file.
//
// Linux/macOS: ~/.config/flitzdrop/config.json
// Windows:     %AppData%\FlitzDrop\config.json
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFileName), nil
}

// NewDeviceID generates a random stable identifier for this device.
func NewDeviceID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate device id: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

// Load reads the saved configuration. On first run, when no config file
// exists, it prompts for a device nickname, saves it, and returns it.
func Load() (*Config, error) {
	return LoadWithIO(os.Stdin, os.Stdout)
}

// LoadWithIO behaves like Load but uses the supplied streams for the
// first-run nickname prompt.
func LoadWithIO(in io.Reader, out io.Writer) (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}

	cfg, err := loadFile(path)
	if err == nil {
		if err := ensureDeviceID(cfg, path); err != nil {
			return nil, err
		}
		return cfg, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	return promptAndSave(path, in, out)
}

// LoadExisting reads an existing configuration without prompting. It returns
// an error wrapping os.ErrNotExist when the config file has not been created.
func LoadExisting() (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	cfg, err := loadFile(path)
	if err != nil {
		return nil, err
	}
	if err := ensureDeviceID(cfg, path); err != nil {
		return nil, err
	}
	return cfg, nil
}

// LoadOrCreateDefault reads the saved configuration and, when no config file
// exists yet, creates one using the system hostname. It never reads from
// standard input, which makes it suitable for tray/GUI launches where no
// terminal is attached.
func LoadOrCreateDefault() (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}

	cfg, err := loadFile(path)
	if err == nil {
		if err := ensureDeviceID(cfg, path); err != nil {
			return nil, err
		}
		return cfg, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	return Create(systemHostname())
}

// DefaultNickname returns the system hostname (or a safe fallback) used when
// no nickname has been saved yet.
func DefaultNickname() string {
	return systemHostname()
}

// Create saves a new configuration with the supplied nickname. Blank or
// whitespace-only nicknames fall back to the system hostname.
func Create(nickname string) (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(nickname)
	if name == "" {
		name = systemHostname()
	}
	deviceID, err := NewDeviceID()
	if err != nil {
		return nil, err
	}
	cfg := &Config{Nickname: name, DeviceID: deviceID, path: path}
	if err := saveFile(path, cfg); err != nil {
		return nil, fmt.Errorf("save config: %w", err)
	}
	return cfg, nil
}

// Rename changes the device nickname and persists it to disk.
func (c *Config) Rename(newName string) error {
	name := strings.TrimSpace(newName)
	if name == "" {
		return errors.New("device nickname cannot be empty")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	path, err := c.resolvePathLocked()
	if err != nil {
		return err
	}
	if c.DeviceID == "" {
		deviceID, err := NewDeviceID()
		if err != nil {
			return err
		}
		c.DeviceID = deviceID
	}

	previousName := c.Nickname
	c.Nickname = name
	if err := saveFile(path, c); err != nil {
		c.Nickname = previousName
		return fmt.Errorf("save config: %w", err)
	}
	c.path = path
	return nil
}

// DeviceId returns the stable device identifier, generating and persisting one
// if the configuration predates device IDs.
func (c *Config) DeviceId() string {
	c.mu.RLock()
	id := c.DeviceID
	c.mu.RUnlock()
	if id != "" {
		return id
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.DeviceID != "" {
		return c.DeviceID
	}
	id, err := NewDeviceID()
	if err != nil {
		return ""
	}
	c.DeviceID = id
	if path, err := c.resolvePathLocked(); err == nil {
		_ = saveFile(path, c)
	}
	return id
}

// IsTrusted reports whether deviceID is trusted with exactly fingerprint.
func (c *Config) IsTrusted(deviceID, fingerprint string) bool {
	deviceID = strings.TrimSpace(deviceID)
	fingerprint = normalizeFingerprint(fingerprint)
	if deviceID == "" || fingerprint == "" {
		return false
	}

	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, peer := range c.TrustedPeers {
		if peer.DeviceID != deviceID {
			continue
		}
		stored := normalizeFingerprint(peer.Fingerprint)
		if len(stored) == len(fingerprint) &&
			subtle.ConstantTimeCompare([]byte(stored), []byte(fingerprint)) == 1 {
			return true
		}
	}
	return false
}

// TrustedPeer returns a saved trusted peer by device ID.
func (c *Config) TrustedPeer(deviceID string) (TrustedPeer, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, peer := range c.TrustedPeers {
		if peer.DeviceID == deviceID {
			return peer, true
		}
	}
	return TrustedPeer{}, false
}

// TrustedPeersList returns a copy of all trusted peers.
func (c *Config) TrustedPeersList() []TrustedPeer {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]TrustedPeer, len(c.TrustedPeers))
	copy(out, c.TrustedPeers)
	return out
}

// TrustPeer adds or updates a trusted peer and persists the configuration.
func (c *Config) TrustPeer(peer TrustedPeer) error {
	peer.DeviceID = strings.TrimSpace(peer.DeviceID)
	peer.Name = strings.TrimSpace(peer.Name)
	peer.Fingerprint = normalizeFingerprint(peer.Fingerprint)
	if peer.DeviceID == "" || peer.Fingerprint == "" {
		return errors.New("trusted peer requires device id and fingerprint")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	path, err := c.resolvePathLocked()
	if err != nil {
		return err
	}

	previous := append([]TrustedPeer(nil), c.TrustedPeers...)
	updated := false
	for index := range c.TrustedPeers {
		if c.TrustedPeers[index].DeviceID == peer.DeviceID {
			c.TrustedPeers[index] = peer
			updated = true
			break
		}
	}
	if !updated {
		c.TrustedPeers = append(c.TrustedPeers, peer)
	}
	if err := saveFile(path, c); err != nil {
		c.TrustedPeers = previous
		return fmt.Errorf("save config: %w", err)
	}
	c.path = path
	return nil
}

// ForgetPeer removes a trusted peer from the store.
func (c *Config) ForgetPeer(deviceID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	path, err := c.resolvePathLocked()
	if err != nil {
		return err
	}

	previous := append([]TrustedPeer(nil), c.TrustedPeers...)
	filtered := c.TrustedPeers[:0]
	for _, peer := range c.TrustedPeers {
		if peer.DeviceID != deviceID {
			filtered = append(filtered, peer)
		}
	}
	c.TrustedPeers = filtered
	if err := saveFile(path, c); err != nil {
		c.TrustedPeers = previous
		return fmt.Errorf("save config: %w", err)
	}
	c.path = path
	return nil
}

// Save persists the configuration to disk.
func (c *Config) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	path, err := c.resolvePathLocked()
	if err != nil {
		return err
	}
	if c.DeviceID == "" {
		deviceID, err := NewDeviceID()
		if err != nil {
			return err
		}
		c.DeviceID = deviceID
	}
	if err := saveFile(path, c); err != nil {
		return err
	}
	c.path = path
	return nil
}

func (c *Config) resolvePathLocked() (string, error) {
	if c.path != "" {
		return c.path, nil
	}
	return Path()
}

func loadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	cfg := &Config{path: path}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.Nickname = strings.TrimSpace(cfg.Nickname)
	if cfg.Nickname == "" {
		return nil, fmt.Errorf("config %s: device nickname is empty", path)
	}
	for index := range cfg.TrustedPeers {
		cfg.TrustedPeers[index].Fingerprint = normalizeFingerprint(cfg.TrustedPeers[index].Fingerprint)
	}
	return cfg, nil
}

func ensureDeviceID(cfg *Config, path string) error {
	cfg.mu.Lock()
	defer cfg.mu.Unlock()
	if cfg.DeviceID != "" {
		return nil
	}
	deviceID, err := NewDeviceID()
	if err != nil {
		return err
	}
	cfg.DeviceID = deviceID
	if err := saveFile(path, cfg); err != nil {
		cfg.DeviceID = ""
		return fmt.Errorf("save device id: %w", err)
	}
	cfg.path = path
	return nil
}

func promptAndSave(path string, in io.Reader, out io.Writer) (*Config, error) {
	defaultName := systemHostname()

	if _, err := fmt.Fprintf(
		out,
		"Welcome to FlitzDrop!\nPlease choose a device nickname for this computer.\nDevice nickname [%s]: ",
		defaultName,
	); err != nil {
		return nil, fmt.Errorf("write nickname prompt: %w", err)
	}

	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("read device nickname: %w", err)
	}

	name := strings.TrimSpace(line)
	if name == "" {
		name = defaultName
	}

	deviceID, err := NewDeviceID()
	if err != nil {
		return nil, err
	}
	cfg := &Config{Nickname: name, DeviceID: deviceID, path: path}
	if err := saveFile(path, cfg); err != nil {
		return nil, fmt.Errorf("save config: %w", err)
	}
	return cfg, nil
}

func systemHostname() string {
	hostname, err := os.Hostname()
	if err == nil {
		if hostname = strings.TrimSpace(hostname); hostname != "" {
			return hostname
		}
	}
	return "FlitzDrop"
}

func normalizeFingerprint(fingerprint string) string {
	cleaned := strings.ToLower(strings.TrimSpace(fingerprint))
	cleaned = strings.ReplaceAll(cleaned, ":", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	return cleaned
}

func saveFile(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	return os.WriteFile(path, data, 0o600)
}
