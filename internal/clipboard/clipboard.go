// Package clipboard provides on-demand access to the system text clipboard.
// Clipboard reads and writes only happen when explicitly requested by a user
// action (a button click or a CLI command), never through background polling.
package clipboard

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	xclip "golang.design/x/clipboard"
)

var (
	initOnce sync.Once
	initErr  error
)

func ensureInitialized() error {
	initOnce.Do(func() {
		initErr = xclip.Init()
	})
	if initErr != nil {
		return fmt.Errorf("system clipboard is unavailable: %w", initErr)
	}
	return nil
}

// ReadText returns the current plain-text clipboard contents. It is only
// called after an explicit user command or button press.
func ReadText() (string, error) {
	if err := ensureInitialized(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := xclip.Read(ctx, xclip.FmtText)
	if errors.Is(err, xclip.ErrNoData) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read system clipboard: %w", err)
	}
	return string(data), nil
}

// WriteText replaces the system clipboard with text.
func WriteText(text string) error {
	if err := ensureInitialized(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := xclip.Write(ctx, xclip.FmtText, []byte(text)); err != nil {
		return fmt.Errorf("write system clipboard: %w", err)
	}
	return nil
}
