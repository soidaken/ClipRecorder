package main

import (
	"cliprecorder/internal/i18n"
	"math"

	"github.com/egoist/mygo/ui"
)

var recordingRatios = []struct {
	label string
	w, h  float32
}{{"9:16", 9, 16}, {"16:9", 16, 9}, {"3:4", 3, 4}, {"4:3", 4, 3}, {"1:1", 1, 1}}

// Keep one dimension, choosing the smaller change to the current rectangle.
// Fit to the desktop and keep the top-left corner whenever possible.
func fitAspect(r ui.Rect, ratio, width, height float32) ui.Rect {
	if r.W <= 0 || r.H <= 0 || ratio <= 0 {
		return r
	}
	w, h := r.W, r.W/ratio
	if math.Abs(float64(r.H*ratio-r.W)) < math.Abs(float64(h-r.H)) {
		w, h = r.H*ratio, r.H
	}
	factor := min(float32(1), width/w, height/h)
	w, h = w*factor, h*factor
	return ui.Rect{X: max(float32(0), min(r.X, width-w)), Y: max(float32(0), min(r.Y, height-h)), W: w, H: h}
}

func (s *selection) applyAspect() {
	if !s.record || s.aspect == 0 || s.rect.W <= 0 || s.rect.H <= 0 {
		return
	}
	r := recordingRatios[s.aspect-1]
	s.rect = fitAspect(s.rect, r.w/r.h, float32(s.desktop.Dx())/float32(s.scale), float32(s.desktop.Dy())/float32(s.scale))
	// Exact ratio with even physical dimensions, as required by H.264.
	unit := max(float32(2), float32(math.Floor(float64(min(s.rect.W*float32(s.scale)/r.w, s.rect.H*float32(s.scale)/r.h)/2)))*2)
	s.rect.W, s.rect.H = unit*r.w/float32(s.scale), unit*r.h/float32(s.scale)
}

func (s *selection) aspectControl(c *ui.Context) {
	ui.Row(c).Padding(2).Gap(2).Radius(controlRadius + 1).Background(ui.RGBA(0, 0, 0, 0.2)).Children(func() {
		item := func(key, label, font string, active bool, onClick func()) {
			b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 10).Radius(controlRadius).Cursor(ui.CursorPointer).
				AlignItems(ui.Center).Justify(ui.Center)
			if b.Clicked() {
				onClick()
			}
			color := muted
			if active {
				b.Background(ui.RGBA(255, 255, 255, 0.14))
				color = ink
			} else if b.Hovered() {
				b.Background(ui.RGBA(255, 255, 255, 0.06))
			}
			b.Role(ui.RoleRadio).Checked(active).Children(func() {
				ui.Text(c, label).Font(font).FontSize(12).TextColor(color).SingleLine()
			})
		}
		item("free", i18n.T("自由"), uiFont, s.aspect == 0, func() {
			s.aspect = 0
			s.ratioOpen = false
		})
		for i, ratio := range recordingRatios {
			idx := i + 1
			item(ratio.label, ratio.label, latinFont, s.aspect == idx, func() {
				if s.aspect == idx {
					s.aspect = 0
				} else {
					s.aspect = idx
					s.applyAspect()
				}
				s.ratioOpen = false
			})
		}
	})
}
