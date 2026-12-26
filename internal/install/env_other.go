//go:build !windows

package install

func addToUserPath() error {
	return nil
}

func removeFromUserPath() error {
	return nil
}
