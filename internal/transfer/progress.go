package transfer

import (
	"io"
	"sync"
	"time"
)

type accountingReader struct {
	reader io.Reader
	onRead func(int)
}

func (r *accountingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 && r.onRead != nil {
		r.onRead(n)
	}
	return n, err
}

type progressTracker struct {
	mu             sync.Mutex
	total          int64
	sent           int64
	phase          string
	callback       func(Progress)
	start          time.Time
	lastEmit       time.Time
	lastSampleTime time.Time
	lastSampleSent int64
	lastSpeed      float64
	finished       bool
}

func newProgressTracker(total int64, phase string, callback func(Progress)) *progressTracker {
	now := time.Now()
	return &progressTracker{
		total:          total,
		phase:          phase,
		callback:       callback,
		start:          now,
		lastSampleTime: now,
	}
}

func (p *progressTracker) setPosition(position int64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if position >= 0 {
		p.sent = position
	}
	p.lastSampleTime = time.Now()
	p.lastSampleSent = p.sent
	p.mu.Unlock()
}

func (p *progressTracker) add(delta int64) {
	if p == nil || delta <= 0 {
		return
	}
	p.mu.Lock()
	p.sent += delta
	p.mu.Unlock()
	p.emit(false)
}

func (p *progressTracker) complete() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.total > 0 && p.sent < p.total {
		p.sent = p.total
	}
	p.finished = true
	p.mu.Unlock()
	p.emit(true)
}

func (p *progressTracker) emit(force bool) {
	if p == nil || p.callback == nil {
		return
	}
	now := time.Now()
	p.mu.Lock()
	if !force && now.Sub(p.lastEmit) < 150*time.Millisecond {
		p.mu.Unlock()
		return
	}
	if sampleElapsed := now.Sub(p.lastSampleTime); sampleElapsed >= 200*time.Millisecond {
		delta := p.sent - p.lastSampleSent
		if delta > 0 {
			p.lastSpeed = float64(delta) / sampleElapsed.Seconds()
		}
		p.lastSampleSent = p.sent
		p.lastSampleTime = now
	}
	percent := 0.0
	if p.total > 0 {
		percent = float64(p.sent) / float64(p.total) * 100
	} else if p.finished {
		percent = 100
	}
	if percent > 100 {
		percent = 100
	}
	if percent < 0 {
		percent = 0
	}
	var eta time.Duration
	if p.total > 0 && p.sent < p.total && p.lastSpeed > 0 {
		remaining := float64(p.total-p.sent) / p.lastSpeed
		eta = time.Duration(remaining * float64(time.Second))
	}
	progress := Progress{
		Transferred:      p.sent,
		Total:            p.total,
		Percent:          percent,
		SpeedBytesPerSec: p.lastSpeed,
		ETA:              eta,
		Phase:            p.phase,
	}
	p.lastEmit = now
	p.mu.Unlock()

	p.callback(progress)
}
