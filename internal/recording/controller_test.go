package recording

import (
	"testing"
	"time"
)

func TestControllerPauseResumeTimeline(t *testing.T) {
	base := time.Date(2026, 12, 14, 2, 0, 0, 0, time.UTC)
	now := base
	qpc := int64(1_000_000_000)
	ctrl := &Controller{
		now: func() time.Time { return now },
		qpc: func() int64 { return qpc },
	}
	advance := func(d time.Duration) {
		now = now.Add(d)
		qpc += d.Nanoseconds() / 100
	}

	if ctrl.Pause() || ctrl.Resume() {
		t.Fatal("pause/resume before start must be a no-op")
	}
	ctrl.start(now, qpc)

	advance(3 * time.Second)
	if got := ctrl.Elapsed(now); got != 3*time.Second {
		t.Fatalf("elapsed = %v, want 3s", got)
	}

	if !ctrl.Pause() {
		t.Fatal("first Pause must succeed")
	}
	if ctrl.Pause() {
		t.Fatal("second Pause while paused must be a no-op")
	}

	// Time passing while paused must not advance elapsed duration.
	advance(10 * time.Second)
	if got := ctrl.Elapsed(now); got != 3*time.Second {
		t.Fatalf("paused elapsed = %v, want 3s", got)
	}
	paused, _, elapsed, gen0 := ctrl.audioSnapshot(now)
	if !paused || elapsed != 3*time.Second || gen0 != 0 {
		t.Fatalf("snapshot while paused: paused=%v elapsed=%v gen=%d", paused, elapsed, gen0)
	}

	if !ctrl.Resume() {
		t.Fatal("Resume must succeed")
	}
	if ctrl.Resume() {
		t.Fatal("second Resume while active must be a no-op")
	}

	advance(2 * time.Second)
	if got := ctrl.Elapsed(now); got != 5*time.Second {
		t.Fatalf("elapsed after resume = %v, want 5s", got)
	}
	paused, originQPC, elapsed, gen1 := ctrl.audioSnapshot(now)
	if paused || elapsed != 5*time.Second || gen1 != 1 {
		t.Fatalf("snapshot after resume: paused=%v elapsed=%v gen=%d", paused, elapsed, gen1)
	}
	// Effective QPC origin shifted forward by the 10 s pause, so (qpc - originQPC) == 5 s.
	if got := (qpc - originQPC) * 100; got != (5 * time.Second).Nanoseconds() {
		t.Fatalf("shifted QPC elapsed = %v, want 5s", time.Duration(got))
	}

	// Second pause & stop while paused: elapsed stays frozen at 5 s.
	if !ctrl.Pause() {
		t.Fatal("second pause failed")
	}
	advance(7 * time.Second)
	if got := ctrl.Elapsed(now); got != 5*time.Second {
		t.Fatalf("elapsed while paused a second time = %v, want 5s", got)
	}
}
