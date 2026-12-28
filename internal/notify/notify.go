// Package notify sends best-effort native desktop notifications without
// keeping any background process or clipboard listener alive.
package notify

// Send displays a native desktop notification. Errors are returned for callers
// that want to log them, but notification failures never fail a transfer.
func Send(title, message string) error {
	return send(title, message)
}
