package recording

import (
	"context"
	"image/gif"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestExportGIFTimingAndSize(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg.exe")
	if err != nil {
		t.Skip("FFmpeg not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	mp4 := filepath.Join(t.TempDir(), "短录屏 sample.mp4")
	if err := runGIFEncoder(ctx, ffmpeg, "-f", "lavfi", "-i", "testsrc2=size=1440x160:rate=30",
		"-t", "0.4", "-c:v", "mpeg4", mp4); err != nil {
		t.Fatal(err)
	}
	path, err := ExportGIF(ctx, mp4)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(filepath.Dir(mp4), "短录屏 sample.gif"); path != want {
		t.Fatalf("exported to %q, want %q", path, want)
	}
	if _, err := os.Stat(mp4); err != nil {
		t.Fatalf("source video should remain available: %v", err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	animation, err := gif.DecodeAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if animation.Config.Width != 1280 || animation.Config.Height != 142 || animation.LoopCount != 0 {
		t.Fatalf("unexpected size or loop count: %dx%d, loop=%d", animation.Config.Width, animation.Config.Height, animation.LoopCount)
	}
	if len(animation.Delay) != 10 {
		t.Fatalf("expected ten frames, got %v", animation.Delay)
	}
	for i, delay := range animation.Delay {
		if delay != 4 {
			t.Errorf("frame %d delay = %d, want 4 centiseconds", i, delay)
		}
	}
}
