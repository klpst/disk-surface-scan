package progress

import (
	"context"
	"sync"
)

// Pause stops the scan between blocks until Toggle is called again.
type Pause struct {
	mu     sync.Mutex
	cond   *sync.Cond
	paused bool
}

// NewPause returns a pause control in the running state.
func NewPause() *Pause {
	p := &Pause{}
	p.cond = sync.NewCond(&p.mu)
	return p
}

// Toggle flips between paused and running. It reports the new paused state.
func (p *Pause) Toggle() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paused = !p.paused
	if !p.paused {
		p.cond.Broadcast()
	}
	return p.paused
}

// Paused reports whether the scan should wait.
func (p *Pause) Paused() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paused
}

// Wait blocks while paused. It returns when the scan is resumed or ctx is done.
// Cancel must also call Broadcast, because cond.Wait does not watch ctx itself.
func (p *Pause) Wait(ctx context.Context) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.paused {
		if ctx.Err() != nil {
			return
		}
		p.cond.Wait()
	}
}

// Broadcast wakes Wait, including after the scan is cancelled.
func (p *Pause) Broadcast() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.cond.Broadcast()
	p.mu.Unlock()
}
