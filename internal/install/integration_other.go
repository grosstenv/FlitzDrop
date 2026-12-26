//go:build !linux && !windows && !darwin

package install

import "errors"

func integrationPaths() []string {
	return nil
}

func enableIntegration(_ string) error {
	return errors.New("file manager integration is not supported on this platform")
}

func disableIntegration() error {
	return nil
}
