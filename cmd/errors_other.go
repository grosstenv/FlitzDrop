//go:build !windows

package cmd

import (
	"fmt"
	"os"
)

// ReportError prints an unhandled error to stderr on platforms with a
// conventional console/terminal channel.
func ReportError(err error) {
	if err == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
}

// notifyInstallWarning is a no-op outside Windows; callers already write the
// warning to the command's error output.
func notifyInstallWarning(error) {}
