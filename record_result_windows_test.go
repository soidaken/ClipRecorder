package main

import (
	"cliprecorder/internal/recording"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestGIFExportDuration(t *testing.T) {
	start := time.Now()
	for _, tc := range []struct {
		duration time.Duration
		want     bool
	}{
		{-time.Second, false},
		{0, false},
		{time.Second, true},
		{12 * time.Second, true},
		{12*time.Second + time.Nanosecond, false},
	} {
		if got := gifExportAvailable(start, start.Add(tc.duration)); got != tc.want {
			t.Errorf("duration %s: GIF available = %v, want %v", tc.duration, got, tc.want)
		}
	}
	if gifExportAvailable(time.Time{}, start) || gifExportAvailable(start, time.Time{}) {
		t.Fatal("recordings with missing timestamps must not offer GIF export")
	}
}

func TestRecordingToolbarGIFToggle(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1400, 900))
	s := &selection{record: true, selected: true, rect: ui.Rect{X: 300, Y: 100, W: 800, H: 500},
		desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: 1,
		options: recording.DefaultOptions(), hardwareChecked: true, gifAvailable: true}
	tt := ui.NewTester(s.view, 1400, 900)
	if s.exportGIF {
		t.Fatal("GIF must start off")
	}
	if err := tt.Click("GIF"); err != nil || !s.exportGIF {
		t.Fatalf("GIF toggle could not be enabled: %v", err)
	}
	if err := tt.Click("GIF"); err != nil || s.exportGIF {
		t.Fatalf("GIF toggle could not be disabled: %v", err)
	}
	s.gifAvailable = false
	tt.Frame()
	if tt.HasText("GIF") {
		t.Fatal("GIF toggle must stay hidden when FFmpeg is unavailable")
	}
}

func TestRecordingBarPauseAndResume(t *testing.T) {
	a := &app{}
	job := &recordJob{start: time.Now().Add(-75 * time.Second), options: recording.DefaultOptions()}
	a.job = job
	tt := ui.NewTester(func(c *ui.Context) { a.recordView(c, job) }, recordingBarWidth, recordingBarHeight)
	if !tt.HasText("暂停") || !tt.HasText("F1") || !tt.HasText("停止") {
		t.Fatalf("recording bar missing pause controls: %q", tt.Texts())
	}
	if err := tt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if !job.paused {
		t.Fatal("clicking Pause must pause the job")
	}
	if !tt.HasText("继续") || !tt.HasText("F2") {
		t.Fatalf("paused bar must show Resume/F2: %q", tt.Texts())
	}
	if err := tt.Click("继续"); err != nil {
		t.Fatal(err)
	}
	if job.paused {
		t.Fatal("clicking Resume must resume the job")
	}
	if !tt.HasText("暂停") || !tt.HasText("F1") {
		t.Fatalf("resumed bar must show Pause/F1: %q", tt.Texts())
	}
}
