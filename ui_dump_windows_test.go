package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cliprecorder/internal/recording"
	"github.com/egoist/mygo/ui"
)

// TestDumpUISnapshots writes PNGs of the main surfaces for a visual review.
// It only runs when CLIPRECORDER_UI_DUMP names a folder.
func TestDumpUISnapshots(t *testing.T) {
	dir := os.Getenv("CLIPRECORDER_UI_DUMP")
	if dir == "" {
		t.Skip("set CLIPRECORDER_UI_DUMP to a folder")
	}
	_ = os.MkdirAll(dir, 0o755)
	save := func(name string, img *image.RGBA) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, img)
	}
	page := func(w, h int) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := uint8(235)
				if (x/40+y/40)%2 == 0 {
					v = 250
				}
				if y > 200 && y < 230 && x > 420 && x < 900 {
					v = 60
				}
				img.SetRGBA(x, y, color.RGBA{v, v, v, 255})
			}
		}
		return img
	}
	newSel := func(record bool) *selection {
		img := page(1400, 800)
		s := &selection{record: record, desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img).Pixelated(), scale: 1,
			selected: true, rect: ui.Rect{X: 400, Y: 120, W: 700, H: 400}, quality: qualityMedium,
			options: recording.DefaultOptions(), hardwareChecked: true, hardwareNames: []string{"NVIDIA H.264 Encoder MFT"}}
		return s
	}
	s := newSel(false)
	s.annotations = []annotation{
		{kind: annotationNumber, number: 1, rect: ui.Rect{X: 450, Y: 160, W: 24, H: 24}},
		{kind: annotationBlackout, rect: ui.Rect{X: 520, Y: 280, W: 220, H: 70}},
	}
	s.numberCount = 1
	s.tool = toolBlackout
	tt := ui.NewTester(s.view, 1400, 800)
	save("shot-toolbar", tt.Image())
	s.moreOpen = true
	tt.Frame()
	save("shot-more", tt.Image())
	s.moreOpen, s.colorOpen = false, true
	tt.Frame()
	save("shot-color", tt.Image())

	r := newSel(true)
	tt = ui.NewTester(r.view, 1400, 800)
	save("record-toolbar", tt.Image())
	r.ratioOpen = true
	tt.Frame()
	save("record-ratio", tt.Image())

	h := newSel(false)
	h.selected = false
	h.windowRects = []image.Rectangle{image.Rect(300, 100, 1000, 600)}
	tt = ui.NewTester(h.view, 1400, 800)
	tt.Move(500, 300)
	save("hover-loupe", tt.Image())

	a := &app{prefs: defaultPrefs()}
	tt = ui.NewTester(a.quickPanelView, quickPanelWidth, quickPanelHeight)
	save("quick-panel", tt.Image())

	thumb := page(400, 240)
	card := &resultCard{opts: resultCardOptions{kind: resultShot, title: "已复制到剪贴板", path: `C:\Users\me\Pictures\ClipRecorder\shot_20261214_013000.000.png`, thumb: thumb, shot: thumb}, deadline: time.Now().Add(time.Hour)}
	card.thumb = ui.NewBitmap(thumbnail(thumb, 160, 112))
	tt = ui.NewTester(func(c *ui.Context) { a.resultCardView(c, card) }, resultCardWidth, resultCardHeight)
	save("result-card", tt.Image())
	video := &resultCard{opts: resultCardOptions{kind: resultVideo, title: "录屏已保存 · 00:12", thumb: thumb}, deadline: time.Now().Add(time.Hour)}
	video.thumb = card.thumb
	tt = ui.NewTester(func(c *ui.Context) { a.resultCardView(c, video) }, resultCardWidth, resultCardHeight)
	save("result-card-video", tt.Image())

	job := &recordJob{start: time.Now().Add(-75 * time.Second), options: recording.DefaultOptions()}
	tt = ui.NewTester(func(c *ui.Context) { a.recordView(c, job) }, recordingBarWidth, recordingBarHeight)
	save("recording-bar", tt.Image())
	job.paused = true
	tt.Frame()
	save("recording-bar-paused", tt.Image())

	p := &colorPicker{value: color.RGBA{30, 136, 229, 255}, valid: true, position: image.Pt(812, 433)}
	p.loupe = ui.NewBitmap(page(11, 11)).Pixelated()
	tt = ui.NewTester(p.view, pickerWidth, pickerHeight)
	save("color-picker", tt.Image())

	for _, dark := range []bool{false, true} {
		for _, pg := range []string{"general", "shortcuts", "shot", "record", "translate", "about"} {
			w := &settingsWindow{page: pg}
			tt = ui.NewTester(func(c *ui.Context) { a.settingsView(c, w) }, 820, 580)
			tt.SetDark(dark)
			tt.Frame()
			suffix := "light"
			if dark {
				suffix = "dark"
			}
			save("settings-"+pg+"-"+suffix, tt.Image())
		}
	}
}
