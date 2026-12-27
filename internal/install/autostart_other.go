//go:build !linux && !windows && !darwin

package install

import "errors"

func autostartPath() (string, error) {
	return "", errors.New("autostart is not supported on this platform")
}

func enableAutostartFor(_ string) error {
	return errors.New("autostart is not supported on this platform")
}

func disableAutostart() error {
	return nil
}

func isAutostartEnabled() bool {
	return false
}
