package device

import (
	"errors"
	"os"
	"sync"
	"syscall"
)

// flushUnsupportedNote is the single warning when no flush command works.
// Raw character devices over USB often reject every fsync-family call.
const flushUnsupportedNote = "Flush to media not supported by this device; timings include the USB bridge cache"

// Syncer pushes written bytes toward the media. Support is detected once;
// later Sync calls reuse that result. An unsupported flush is not an error.
type Syncer struct {
	mu   sync.Mutex
	fn   func(*os.File) error
	note string
}

// NewSyncer probes f once. The first command that is not ENOTTY, ENOTSUP, or
// EINVAL is the one Sync will use. When every command is unsupported, Sync
// is a no-op and Note explains that timings include the bridge cache.
func NewSyncer(f *os.File) *Syncer {
	s := &Syncer{}
	if f == nil {
		return s
	}
	for _, fn := range flushCandidates() {
		err := fn(f)
		if err == nil || !flushUnsupported(err) {
			s.fn = fn
			return s
		}
	}
	s.note = flushUnsupportedNote
	return s
}

// Sync flushes f. A failed write is not this function's concern: callers
// must return a short or failed pwrite before calling Sync. ENOTTY, ENOTSUP,
// and EINVAL downgrade this Syncer to "no flush" and return nil.
func (s *Syncer) Sync(f *os.File) error {
	if s == nil || f == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fn == nil {
		return nil
	}
	err := s.fn(f)
	if err == nil {
		return nil
	}
	if flushUnsupported(err) {
		s.fn = nil
		s.note = flushUnsupportedNote
		return nil
	}
	return err
}

// Note is empty when a flush command is in use.
func (s *Syncer) Note() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.note
}

func flushUnsupported(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, syscall.ENOTTY) ||
		errors.Is(err, syscall.EINVAL) ||
		errors.Is(err, syscall.ENOTSUP) ||
		errors.Is(err, syscall.EOPNOTSUPP)
}

var (
	hookMu sync.Mutex
	hookFn func(*os.File) error
)

// SetFlushHook replaces flush probing. Tests use it to simulate a raw disk
// that rejects fsync. The returned function restores the previous hook.
func SetFlushHook(fn func(*os.File) error) (restore func()) {
	hookMu.Lock()
	prev := hookFn
	hookFn = fn
	hookMu.Unlock()
	return func() {
		hookMu.Lock()
		hookFn = prev
		hookMu.Unlock()
	}
}

func flushCandidates() []func(*os.File) error {
	hookMu.Lock()
	fn := hookFn
	hookMu.Unlock()
	if fn != nil {
		return []func(*os.File) error{fn}
	}
	return platformFlushCandidates()
}
