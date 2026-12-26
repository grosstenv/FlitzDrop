// Package config manages FlitzDrop's persistent device configuration.
package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const configFileName = "config.json"

// Config contains the persisted settings for this FlitzDrop device.
type Config struct {
	Nickname string `json:"nickname"`
	path     string
}

// Path returns the platform-specific location of FlitzDrop's config file.
//
// Linux:   ~/.config/flitzdrop/config.json
// Windows: %AppData%\FlitzDrop\config.json
func Path() (string, error) {
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		if appData == "" {
			dir, err := os.UserConfigDir()
			if err != nil {
				return "", fmt.Errorf("determine AppData directory: %w", err)
			}
			appData = dir
		}
		return filepath.Join(appData, "FlitzDrop", configFileName), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	return filepath.Join(home, ".config", "flitzdrop", configFileName), nil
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
	return loadFile(path)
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
	cfg := &Config{Nickname: name, path: path}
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

	path := c.path
	if path == "" {
		var err error
		path, err = Path()
		if err != nil {
			return err
		}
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
	return cfg, nil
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

	cfg := &Config{Nickname: name, path: path}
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
