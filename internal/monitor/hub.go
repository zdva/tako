package monitor

import (
	"context"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/zdva/tako/internal/model"
)

// Target is a machine the hub can measure.
type Target struct {
	Host model.ID
	// OS is the saved system of the host, a hint only: the machine is probed.
	OS   model.OSKind
	Exec Exec
	Ping func(ctx context.Context) (time.Duration, error)
}

// HubOptions configure a [Hub].
type HubOptions struct {
	// Interval is the time between samples; zero is [DefaultInterval].
	Interval time.Duration
	// OnChange is told when what a host's footer shows has changed, or its
	// failure state has, and on every sample of the focused host. It is
	// called from sampler goroutines and must only post work elsewhere.
	OnChange func(model.ID)
	// Step is how many percentage points a footer reading must move from
	// what the window last showed before the window is told; zero is
	// [DefaultStep]. A busy machine's CPU wobbles by a point or two every
	// sample, and every redraw of the window costs more than the sampling.
	Step int
	// MinGap is the shortest time between two calls of OnChange about the
	// fleet (changes in between are merged into one later call); zero is
	// [DefaultMinGap], negative turns merging off. The focused host and
	// failures are never held back.
	MinGap time.Duration
	// Sampler hooks for tests.
	Jitter float64
}

// Defaults of [HubOptions].
const (
	DefaultStep   = 3
	DefaultMinGap = time.Second
)

// Hub measures many machines and keeps their history. It tells the window
// about a host only when something visible changed, so an idle fleet costs no
// redraws.
type Hub struct {
	opts HubOptions
	ctx  context.Context //nolint:containedctx // the lifetime of every sampler the hub starts
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu       sync.Mutex
	hosts    map[model.ID]*watched
	interval time.Duration
	paused   bool
	focus    model.ID
	// lastWake and timer merge changes: see HubOptions.MinGap.
	lastWake time.Time
	timer    *time.Timer
}

type watched struct {
	target  Target
	series  *Series
	sampler *Sampler
	last    shown
	cancel  context.CancelFunc
}

// shown is what the footer displays, rounded the way it is displayed.
type shown struct {
	cpu, mem, disk, gpu int
	failing             bool
	known               bool
}

// differs reports whether the footer must be redrawn to go from s to o: a
// reading appeared or failed, or one moved by at least step points.
func (s shown) differs(o shown, step int) bool {
	if s.failing != o.failing || s.known != o.known {
		return true
	}
	far := func(a, b int) bool { return a-b >= step || b-a >= step }
	return far(s.cpu, o.cpu) || far(s.mem, o.mem) || far(s.disk, o.disk) || far(s.gpu, o.gpu)
}

// NewHub returns a hub that measures until Close.
func NewHub(o HubOptions) *Hub {
	ctx, stop := context.WithCancel(context.Background())
	return &Hub{
		opts: o, ctx: ctx, stop: stop, hosts: map[model.ID]*watched{},
		interval: cmpOr(o.Interval, DefaultInterval),
	}
}

func cmpOr[T comparable](v, def T) T {
	var zero T
	if v == zero {
		return def
	}
	return v
}

// Watch starts measuring a machine; watching one already watched replaces its
// connection (the session was recreated) and keeps its history.
func (h *Hub) Watch(t Target) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.hosts[t.Host]
	if w == nil {
		w = &watched{series: &Series{}}
		h.hosts[t.Host] = w
	} else if w.cancel != nil {
		w.cancel()
	}
	w.target = t
	ctx, cancel := context.WithCancel(h.ctx)
	w.cancel = cancel
	h.wg.Go(func() { h.measure(ctx, w, t) })
}

// measure probes the OS, then samples until ctx ends.
func (h *Hub) measure(ctx context.Context, w *watched, t Target) {
	// The host's saved system is only a hint: a wrong one (a Linux box saved
	// as macOS) would never produce a reading, and the probe is one cheap
	// command, so the machine is always asked.
	os := h.probe(ctx, t)
	if ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	interval, paused := h.interval, h.paused
	h.mu.Unlock()
	s := StartSampler(ctx, SamplerOptions{
		Collector: ForOS(os), Exec: t.Exec, Ping: t.Ping, Interval: interval, Jitter: h.opts.Jitter,
		Paused:   paused,
		OnSample: func(p Sample) { w.series.Add(p); h.notify(t.Host, w, false) },
		OnInfo:   func(i Info) { w.series.SetInfo(i); h.notify(t.Host, w, false) }, // only the monitor page shows it
		OnFail:   func(err error) { w.series.Fail(err); h.notify(t.Host, w, true) },
	})
	h.mu.Lock()
	w.sampler = s
	// SetPaused may have flipped while the probe ran, before this sampler
	// was published.
	if h.paused {
		s.Pause()
	}
	h.mu.Unlock()
	<-ctx.Done()
	s.Close()
}

// probe finds out whether the machine is Unix-like or Windows, retrying until
// the connection is up.
func (h *Hub) probe(ctx context.Context, t Target) model.OSKind {
	for delay := time.Second; ; delay = min(delay*2, 15*time.Second) {
		pctx, cancel := context.WithTimeout(ctx, defaultTimeout)
		out, err := t.Exec(pctx, ProbeCommand)
		cancel()
		if ctx.Err() != nil {
			return ""
		}
		// A command that ran and failed ("uname" is not a command) is a
		// Windows machine; a command that could not run is a connection
		// that is not up yet.
		if err == nil || len(out) > 0 || strings.Contains(err.Error(), "exited with status") {
			return DetectOS(out, err)
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(delay):
		}
	}
}

// notify tells the window when the footer's numbers moved enough to see.
func (h *Hub) notify(id model.ID, w *watched, force bool) {
	cur := h.display(w)
	h.mu.Lock()
	urgent := force || id == h.focus
	changed := urgent || cur.differs(w.last, cmpOr(h.opts.Step, DefaultStep))
	if changed {
		w.last = cur
	}
	cb := h.opts.OnChange
	fire := changed && cb != nil
	if fire && !urgent {
		fire = h.admit(id)
	} else if fire {
		h.lastWake = time.Now()
	}
	h.mu.Unlock()
	if fire {
		cb(id)
	}
}

// admit decides, with h.mu held, whether a change may call OnChange now. Too
// soon after the last call, it arms a timer that calls it once later for all
// the changes that arrive meanwhile.
func (h *Hub) admit(id model.ID) bool {
	gap := cmpOr(h.opts.MinGap, DefaultMinGap)
	now := time.Now()
	if gap < 0 || now.Sub(h.lastWake) >= gap {
		h.lastWake = now
		return true
	}
	if h.timer == nil && h.ctx.Err() == nil {
		h.timer = time.AfterFunc(gap-now.Sub(h.lastWake), func() {
			h.mu.Lock()
			h.timer = nil
			h.lastWake = time.Now()
			cb := h.opts.OnChange
			closed := h.ctx.Err() != nil
			h.mu.Unlock()
			if cb != nil && !closed {
				cb(id)
			}
		})
	}
	return false
}

func (h *Hub) display(w *watched) shown {
	s := shown{}
	s.failing, _ = w.series.Failing()
	if p, ok := w.series.Latest(); ok {
		s.known = true
		s.cpu, s.mem, s.disk = int(math.Round(p.CPU)), int(math.Round(p.MemPercent())), int(math.Round(p.DiskMax()))
		s.gpu = int(math.Round(p.GPUUtil()))
	}
	return s
}

// Series returns a host's history, or nil if it is not watched.
func (h *Hub) Series(id model.ID) *Series {
	h.mu.Lock()
	defer h.mu.Unlock()
	if w := h.hosts[id]; w != nil {
		return w.series
	}
	return nil
}

// Watching reports whether a host is being measured.
func (h *Hub) Watching(id model.ID) bool { return h.Series(id) != nil }

// Forget stops measuring a host and drops its history.
func (h *Hub) Forget(id model.ID) {
	h.mu.Lock()
	w := h.hosts[id]
	delete(h.hosts, id)
	h.mu.Unlock()
	if w != nil && w.cancel != nil {
		w.cancel()
	}
}

// SetInterval changes how often every host is sampled.
func (h *Hub) SetInterval(d time.Duration) {
	h.mu.Lock()
	h.interval = cmpOr(d, DefaultInterval)
	var all []*Sampler
	for _, w := range h.hosts {
		if w.sampler != nil {
			all = append(all, w.sampler)
		}
	}
	d = h.interval
	h.mu.Unlock()
	for _, s := range all {
		s.SetInterval(d)
	}
}

// SetPaused stops (or restarts) all sampling, for a window nobody can see.
func (h *Hub) SetPaused(p bool) {
	h.mu.Lock()
	h.paused = p
	var all []*Sampler
	for _, w := range h.hosts {
		if w.sampler != nil {
			all = append(all, w.sampler)
		}
	}
	h.mu.Unlock()
	for _, s := range all {
		if p {
			s.Pause()
		} else {
			s.Resume()
		}
	}
}

// SetFocus names the host whose page is open: it is reported on every sample,
// not only when the footer's numbers change. An empty ID clears it.
func (h *Hub) SetFocus(id model.ID) {
	h.mu.Lock()
	h.focus = id
	h.mu.Unlock()
}

// Close stops every sampler and waits for them.
func (h *Hub) Close() {
	h.stop()
	h.mu.Lock()
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	h.mu.Unlock()
	h.wg.Wait()
}
