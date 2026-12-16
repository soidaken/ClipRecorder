package recording

import (
	"sync"
	"time"
)

// Controller pauses and resumes an active recording while keeping video and
// audio timelines aligned: paused wall-clock time is subtracted from both
// timestamps and WASAPI's QPC origin.
type Controller struct {
	mu             sync.Mutex
	now            func() time.Time
	qpc            func() int64
	started        bool
	originTime     time.Time
	originQPC      int64
	paused         bool
	pausedAt       time.Time
	pausedAtQPC    int64
	pausedDuration time.Duration
	pausedQPC      int64
	generation     uint64
}

// NewController creates a controller ready to be passed to RecordWithController.
func NewController() *Controller {
	return &Controller{now: time.Now, qpc: qpcNow}
}

func (c *Controller) nowTime() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *Controller) nowQPC() int64 {
	if c.qpc != nil {
		return c.qpc()
	}
	return qpcNow()
}

func (c *Controller) start(t0 time.Time, qpc0 int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.started = true
	c.originTime = t0
	c.originQPC = qpc0
	c.paused = false
	c.pausedDuration = 0
	c.pausedQPC = 0
	c.generation = 0
}

// Pause freezes the recording timeline. Returns false when already paused or
// not yet started.
func (c *Controller) Pause() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.started || c.paused {
		return false
	}
	c.paused = true
	c.pausedAt = c.nowTime()
	c.pausedAtQPC = c.nowQPC()
	return true
}

// Resume continues a paused recording from where it stopped. Returns false
// when not paused.
func (c *Controller) Resume() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.started || !c.paused {
		return false
	}
	now := c.nowTime()
	qpc := c.nowQPC()
	if d := now.Sub(c.pausedAt); d > 0 {
		c.pausedDuration += d
	}
	if dq := qpc - c.pausedAtQPC; dq > 0 {
		c.pausedQPC += dq
	}
	c.paused = false
	c.generation++
	return true
}

// Paused reports whether the recording is currently paused.
func (c *Controller) Paused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused
}

// Elapsed returns the active recorded duration at now, excluding paused spans.
func (c *Controller) Elapsed(now time.Time) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.elapsedLocked(now)
}

func (c *Controller) elapsedLocked(now time.Time) time.Duration {
	if !c.started {
		return 0
	}
	ref := now
	if c.paused {
		ref = c.pausedAt
	}
	d := ref.Sub(c.originTime) - c.pausedDuration
	if d < 0 {
		return 0
	}
	return d
}

// audioSnapshot returns a consistent view of pause state, the QPC origin
// shifted past all completed pauses, active elapsed time, and the resume
// generation counter so audio devices re-anchor after each resume.
func (c *Controller) audioSnapshot(now time.Time) (paused bool, originQPC int64, elapsed time.Duration, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused, c.originQPC + c.pausedQPC, c.elapsedLocked(now), c.generation
}
