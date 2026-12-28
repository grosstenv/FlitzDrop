package transfer

import (
	"context"
	"time"
)

// Progress describes the current state of an outgoing or incoming transfer.
type Progress struct {
	Transferred      int64
	Total            int64
	Percent          float64
	SpeedBytesPerSec float64
	ETA              time.Duration
	Phase            string
}

// Options configures transfer behaviors and callbacks.
type Options struct {
	Context   context.Context
	PINPrompt PINPromptFunc
	Progress  func(Progress)
}
