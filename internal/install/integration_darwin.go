//go:build darwin

package install

func integrationPaths() []string {
	return nil
}

func enableIntegration(_ string) error {
	return nil
}

func disableIntegration() error {
	return nil
}
