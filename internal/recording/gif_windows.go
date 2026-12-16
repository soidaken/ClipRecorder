package recording

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const (
	GIFMaxDuration = 12 * time.Second
	GIFFPS         = 25
	GIFMaxEdge     = 1280
)

var ErrGIFEncoderUnavailable = errors.New("ffmpeg executable unavailable")

// GIFEncoderAvailable reports whether ExportGIF can run: it needs ffmpeg.exe
// on PATH.
func GIFEncoderAvailable() bool {
	_, err := exec.LookPath("ffmpeg.exe")
	return err == nil
}

// ExportGIF converts a finalized MP4 and publishes the GIF only after encoding succeeds.
func ExportGIF(ctx context.Context, source string) (string, error) {
	ffmpeg, err := exec.LookPath("ffmpeg.exe")
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrGIFEncoderUnavailable, err)
	}
	dir, err := os.MkdirTemp(filepath.Dir(source), ".cliprecorder-gif-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	palette := filepath.Join(dir, "palette.png")
	output := filepath.Join(dir, "recording.gif")
	dest := strings.TrimSuffix(source, filepath.Ext(source)) + ".gif"
	videoFilter := fmt.Sprintf(
		"fps=%d:eof_action=pass,scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease:flags=lanczos",
		GIFFPS, GIFMaxEdge, GIFMaxEdge,
	)
	// Decode twice so palette generation never needs to buffer the full video.
	if err := runGIFEncoder(ctx, ffmpeg, "-i", source, "-map", "0:v:0",
		"-vf", videoFilter+",palettegen=stats_mode=diff", "-an",
		"-frames:v", "1", "-update", "1", palette); err != nil {
		return "", err
	}
	if err := runGIFEncoder(ctx, ffmpeg, "-i", source, "-i", palette,
		"-filter_complex", "[0:v:0]"+videoFilter+"[frames];[frames][1:v:0]paletteuse=dither=bayer:bayer_scale=3:diff_mode=rectangle[gif]",
		"-map", "[gif]", "-an", "-loop", "0", "-final_delay", strconv.Itoa(100/GIFFPS),
		"-frames:v", strconv.Itoa(int(GIFMaxDuration/time.Second)*GIFFPS), output); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.Rename(output, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func runGIFEncoder(ctx context.Context, ffmpeg string, args ...string) error {
	cmd := exec.CommandContext(ctx, ffmpeg, append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-abort_on", "empty_output"}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil && strings.TrimSpace(string(output)) != "" {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return err
}
