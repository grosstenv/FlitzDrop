//go:build !windows

package install

// isReplacementBlockedError is only relevant on Windows, where a running
// executable is locked against replacement.
func isReplacementBlockedError(error) bool {
	return false
}
