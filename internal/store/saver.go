package store

import (
	"sync"
	"time"
)

// Saver coalesces many "something changed" signals into one write: the
// change is applied to memory immediately and Request schedules the disk
// write after a quiet period. Writes never overlap.
//
// The save function is called from a timer goroutine or from Flush, never
// concurrently with itself, and must be safe to run alongside the code that
// calls Request.
type Saver struct {
	delay time.Duration
	save  func() error
	onErr func(error)

	mu      sync.Mutex // guards the fields below; cond waits on it
	cond    *sync.Cond
	timer   *time.Timer
	pending bool
	writing bool // a save has started and has not finished
	closed  bool
}

// NewSaver returns a Saver that calls save delay after the last Request.
// onErr, if non-nil, receives save errors.
func NewSaver(delay time.Duration, save func() error, onErr func(error)) *Saver {
	s := &Saver{delay: delay, save: save, onErr: onErr}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// Request schedules a save. Repeated requests within the delay share one
// write. A request that arrives while a save is running is written when
// that save finishes, not after another delay.
func (s *Saver) Request() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.pending = true
	if s.writing {
		return
	}
	if s.timer == nil {
		s.timer = time.AfterFunc(s.delay, s.fire)
		return
	}
	s.timer.Reset(s.delay)
}

func (s *Saver) fire() {
	s.mu.Lock()
	if !s.pending || s.writing || s.closed {
		s.mu.Unlock()
		return
	}
	s.pending = false
	s.writing = true
	s.mu.Unlock()
	s.finishWrite()
}

// finishWrite runs the save and any change that arrived during it. writing
// is already true.
func (s *Saver) finishWrite() {
	for {
		s.run()
		s.mu.Lock()
		again := s.pending && !s.closed
		if again {
			s.pending = false
		} else {
			s.writing = false
		}
		s.cond.Broadcast()
		s.mu.Unlock()
		if !again {
			return
		}
	}
}

func (s *Saver) run() {
	if err := s.save(); err != nil && s.onErr != nil {
		s.onErr(err)
	}
}

// Flush writes a pending change now and waits for a save that has already
// started. When it returns, every change requested before the call has been
// passed to save, so a file read immediately afterwards sees it.
func (s *Saver) Flush() {
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	for {
		for s.writing {
			s.cond.Wait()
		}
		if !s.pending || s.closed {
			s.mu.Unlock()
			return
		}
		s.pending = false
		s.writing = true
		s.mu.Unlock()
		s.finishWrite()
		s.mu.Lock()
	}
}

// Close flushes and stops the saver; later Requests are ignored.
func (s *Saver) Close() {
	s.Flush()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}
