package main

import (
	"cliprecorder/internal/capture"
	"cliprecorder/internal/i18n"
	"cliprecorder/internal/localocr"
	"fmt"
	"image"
	"image/color"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) recognizeSelection(s *selection) {
	r := s.physicalRect()
	if r.Empty() || a.selection != s {
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	screenRect := r.Add(s.desktop.Min)
	for y := 0; y < r.Dy(); y++ {
		copy(img.Pix[y*img.Stride:y*img.Stride+r.Dx()*4], s.snapshot.Pix[(r.Min.Y+y)*s.snapshot.Stride+r.Min.X*4:(r.Min.Y+y)*s.snapshot.Stride+r.Max.X*4])
	}
	s.window.Close()
	go func() {
		text, err := localocr.Recognize(img)
		if err == nil && strings.TrimSpace(text) == "" {
			a.notify(i18n.T("文字识别失败"), i18n.T("未识别到文字"))
			return
		}
		if err == nil {
			err = copyTextToClipboard(text)
		}
		if err != nil {
			a.notify(i18n.T("文字识别失败"), err.Error())
			return
		}
		mygo.RunOnMain(func() { a.showOCRSuccess(screenRect) })
	}()
}

// showOCRSuccess briefly confirms the copy without taking focus.
func (a *app) showOCRSuccess(selection image.Rectangle) {
	const width, height = 190, 52
	w := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray: a.tray, Width: width, Height: height, Hidden: true,
		Content: ui.View(func(c *ui.Context) {
			toolTheme(c)
			ui.Row(c).Fill().AlignItems(ui.Center).Justify(ui.Center).PassThrough().Children(func() {
				ui.Row(c).Height(38).Padding(0, 18).Gap(8).Radius(19).AlignItems(ui.Center).
					Background(ui.RGBA(20, 25, 32, 0.9)).Border(1, ui.RGBA(255, 255, 255, 0.14)).PassThrough().Children(func() {
					ui.Box(c).Size(7, 7).Radius(3.5).Background(ui.RGB(110, 210, 155)).PassThrough()
					ui.Text(c, i18n.T("识别成功")).Font(uiFont).FontSize(14).TextColor(ui.RGB(242, 245, 248)).PassThrough()
				})
			})
		}),
	})
	disableWindowAnimation(w)
	w.ShowInactive()
	center := selection.Min.Add(selection.Size().Div(2))
	// Move first, then read the target monitor's DPI before final positioning.
	for i := 0; i < 2; i++ {
		scale := windowScale(w)
		ww, hh := int(width*scale), int(height*scale)
		placePhysical(w, image.Rect(center.X-ww/2, center.Y-hh/2, center.X-ww/2+ww, center.Y-hh/2+hh))
	}
	time.AfterFunc(1500*time.Millisecond, func() { mygo.RunOnMain(func() { w.Close() }) })
}

type colorPicker struct {
	window   *mygo.Window
	hook     uintptr
	callback uintptr
	done     chan struct{}
	position image.Point
	value    color.RGBA
	valid    bool
	placed   image.Rectangle
}
type mouseHookData struct {
	X, Y                   int32
	MouseData, Flags, Time uint32
	Extra                  uintptr
}

var (
	pickerUser    = syscall.NewLazyDLL("user32.dll")
	pickerGDI     = syscall.NewLazyDLL("gdi32.dll")
	pickerCursor  = pickerUser.NewProc("GetCursorPos")
	pickerDC      = pickerUser.NewProc("GetDC")
	pickerRelease = pickerUser.NewProc("ReleaseDC")
	pickerPixel   = pickerGDI.NewProc("GetPixel")
	pickerHook    = pickerUser.NewProc("SetWindowsHookExW")
	pickerUnhook  = pickerUser.NewProc("UnhookWindowsHookEx")
	pickerNext    = pickerUser.NewProc("CallNextHookEx")
)

func screenColor(p image.Point) (color.RGBA, bool) {
	dc, _, _ := pickerDC.Call(0)
	if dc == 0 {
		return color.RGBA{}, false
	}
	defer pickerRelease.Call(0, dc)
	v, _, _ := pickerPixel.Call(dc, uintptr(int32(p.X)), uintptr(int32(p.Y)))
	if uint32(v) == 0xffffffff {
		return color.RGBA{}, false
	}
	return color.RGBA{R: uint8(v), G: uint8(v >> 8), B: uint8(v >> 16), A: 255}, true
}
func colorHex(c color.RGBA) string { return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B) }
func pickerPlacement(p image.Point, desktop image.Rectangle, w, h, gap int) image.Rectangle {
	x, y := p.X+gap, p.Y+gap
	if x+w > desktop.Max.X {
		x = p.X - gap - w
	}
	if y+h > desktop.Max.Y {
		y = p.Y - gap - h
	}
	x = max(desktop.Min.X, min(x, desktop.Max.X-w))
	y = max(desktop.Min.Y, min(y, desktop.Max.Y-h))
	return image.Rect(x, y, x+w, y+h)
}
func (a *app) beginColorPicker() {
	if a.selection != nil || a.keyDialog != nil || a.picker != nil {
		return
	}
	a.closeTranslation()
	p := &colorPicker{done: make(chan struct{})}
	a.picker = p
	p.callback = syscall.NewCallback(func(code int32, msg uintptr, data uintptr) uintptr {
		if code >= 0 && (msg == 0x0201 || msg == 0x0204) {
			event := (*mouseHookData)(unsafe.Pointer(data))
			pos := image.Pt(int(event.X), int(event.Y))
			col, ok := screenColor(pos)
			mygo.RunOnMain(func() {
				if a.picker != p {
					return
				}
				p.window.Close()
				if msg == 0x0201 {
					if !ok {
						a.notify(i18n.T("取色失败"), "")
						return
					}
					if err := copyTextToClipboard(colorHex(col)); err != nil {
						a.notify(i18n.T("取色失败"), err.Error())
					} else {
						a.notify(i18n.T("颜色已复制"), colorHex(col))
					}
				}
			})
			return 1
		}
		v, _, _ := pickerNext.Call(0, uintptr(code), msg, data)
		return v
	})
	p.hook, _, _ = pickerHook.Call(14, p.callback, 0, 0)
	if p.hook == 0 {
		a.picker = nil
		a.notify(i18n.T("取色失败"), "无法监听鼠标")
		return
	}
	p.window = mygo.NewWindow(mygo.WindowOptions{Title: "ClipRecorder · Color", Width: 230, Height: 90, Hidden: true, Frameless: true, Panel: true, AlwaysOnTop: true, SkipTaskbar: true, DisableResize: true, DisableShadow: true, Content: ui.View(func(c *ui.Context) { p.view(c) })})
	disableWindowAnimation(p.window)
	p.window.SetIgnoreMouseEvents(true)
	p.window.OnClosed(func() {
		close(p.done)
		pickerUnhook.Call(p.hook)
		mygo.GlobalShortcut.Unregister("Escape")
		if a.picker == p {
			a.picker = nil
		}
	})
	if err := mygo.GlobalShortcut.Register("Escape", func() {
		if a.picker == p {
			p.window.Close()
		}
	}); err != nil {
		p.window.Close()
		a.notify(i18n.T("快捷键注册失败"), err.Error())
		return
	}
	p.update()
	p.window.ShowInactive()
	go func() {
		t := time.NewTicker(40 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-p.done:
				return
			case <-t.C:
				mygo.RunOnMain(func() {
					if a.picker == p {
						p.update()
					}
				})
			}
		}
	}()
}
func (p *colorPicker) update() {
	var pt struct{ X, Y int32 }
	ok, _, _ := pickerCursor.Call(uintptr(unsafe.Pointer(&pt)))
	if ok == 0 {
		return
	}
	pos := image.Pt(int(pt.X), int(pt.Y))
	if !pos.In(p.placed) {
		if c, valid := screenColor(pos); valid {
			p.value, p.valid = c, true
		}
	}
	p.position = pos
	scale := windowScale(p.window)
	w, h, gap := int(230*scale), int(90*scale), int(22*scale)
	next := pickerPlacement(pos, capture.Desktop(), w, h, gap)
	if next != p.placed {
		p.placed = next
		placePhysical(p.window, next)
	}
	p.window.Invalidate()
}
func (p *colorPicker) view(c *ui.Context) {
	toolTheme(c)
	root := ui.Column(c).Fill().Padding(10, 12).Gap(5).Background(ui.RGB(25, 31, 38))
	root.Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(40, 40).Radius(7).Background(ui.RGB(p.value.R, p.value.G, p.value.B)).Border(1, ui.RGBA(255, 255, 255, 0.3))
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, colorHex(p.value)).Font("Segoe UI").FontSize(16).FontWeight(700).TextColor(ink)
				ui.Text(c, fmt.Sprintf("RGB %d, %d, %d", p.value.R, p.value.G, p.value.B)).Font("Segoe UI").FontSize(12).TextColor(muted)
			})
		})
		ui.Text(c, i18n.T("左键复制 · Esc / 右键取消")).FontSize(11).TextColor(muted)
	})
}
