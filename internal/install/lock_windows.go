//go:build windows

package install

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isReplacementBlockedError reports whether replacing an existing executable
// failed because the destination is currently running or otherwise locked. In
// that case the existing installed copy is already usable and must be kept.
func isReplacementBlockedError(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION) ||
		errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_USER_MAPPED_FILE)
}
