package main

import (
	"context"
	"errors"
	"image"
	"time"

	"cliprecorder/internal/i18n"
	"cliprecorder/internal/recording"
	"github.com/egoist/mygo"
)

func gifExportAvailable(start, stop time.Time) bool {
	if start.IsZero() || !stop.After(start) {
		return false
	}
	return stop.Sub(start) <= recording.GIFMaxDuration
}

func (a *app) exportRecordingGIF(mp4 string, thumb image.Image) {
	a.gifExports++
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		path, err := recording.ExportGIF(ctx, mp4)
		mygo.RunOnMain(func() {
			a.gifExports--
			if err != nil {
				detail := err.Error()
				if errors.Is(err, recording.ErrGIFEncoderUnavailable) {
					detail = i18n.T("找不到 FFmpeg")
				}
				a.notify(i18n.T("GIF 导出失败"), detail)
			} else {
				a.showResultCard(resultCardOptions{kind: resultGIF, path: path, thumb: thumb, title: i18n.T("GIF 已保存")})
			}
			if a.quitting && a.job == nil && a.gifExports == 0 {
				mygo.App.Quit()
			}
		})
	}()
}
