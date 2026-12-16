package main

import (
	"cliprecorder/internal/capture"
	"cliprecorder/internal/i18n"
	"cliprecorder/internal/localocr"
	"fmt"
	"image"
	"image/color"
	"math"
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
	img := s.cropSnapshot(r)
	screenRect := r.Add(s.desktop.Min)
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
		center := screenRect.Min.Add(screenRect.Size().Div(2))
		mygo.RunOnMain(func() { a.showCopiedPill(i18n.T("识别成功，已复制"), center) })
	}()
}

// showCopiedPill briefly confirms a copy where the user is looking, without
// taking the focus: the one feedback of every quick copy (OCR, color).
func (a *app) showCopiedPill(text string, center image.Point) {
	font := ui.Font{Family: uiFont, Size: 14}
	tw, _ := ui.ShapeText(text, font, 0).Size()
	width, height := int(math.Ceil(float64(tw)))+62, 52
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "ClipRecorder", Width: width, Height: height, Hidden: true, Frameless: true, Panel: true,
		AlwaysOnTop: true, SkipTaskbar: true, DisableResize: true, DisableShadow: true, Transparent: true,
		Content: ui.View(func(c *ui.Context) {
			toolTheme(c)
			ui.Row(c).Fill().AlignItems(ui.Center).Justify(ui.Center).PassThrough().Children(func() {
				ui.Row(c).Height(38).Padding(0, 16, 0, 12).Gap(8).Radius(19).AlignItems(ui.Center).
					Background(ui.RGBA(20, 25, 32, 0.92)).Border(1, ui.RGBA(255, 255, 255, 0.14)).PassThrough().Children(func() {
					ui.Icon(c, icon("checkmark_circle", true)).Size(18, 18).TextColor(ui.RGB(108, 203, 95)).PassThrough()
					ui.Text(c, text).Font(uiFont).FontSize(14).TextColor(ink).SingleLine().PassThrough()
				})
			})
		}),
	})
	disableWindowAnimation(w)
	w.SetIgnoreMouseEvents(true)
	// Move first, then read the target monitor's DPI before final positioning.
	for i := 0; i < 2; i++ {
		scale := windowScale(w)
		ww, hh := int(float64(width)*scale), int(float64(height)*scale)
		placePhysical(w, image.Rect(center.X-ww/2, center.Y-hh/2, center.X-ww/2+ww, center.Y-hh/2+hh))
	}
	w.ShowInactive()
	time.AfterFunc(1400*time.Millisecond, func() { mygo.RunOnMain(func() { w.Close() }) })
}

type colorFormat int

const (
	formatHex colorFormat = iota
	formatRGB
	formatHSL
)

// pickerFormat is the format the picker copies, kept between uses.
var pickerFormat = formatHex

func (f colorFormat) text(c color.RGBA) string {
	switch f {
	case formatRGB:
		return fmt.Sprintf("rgb(%d, %d, %d)", c.R, c.G, c.B)
	case formatHSL:
		h, s, l := rgbToHSL(c)
		return fmt.Sprintf("hsl(%d, %d%%, %d%%)", h, s, l)
	default:
		return colorHex(c)
	}
}

func rgbToHSL(c color.RGBA) (int, int, int) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	high, low := max(r, g, b), min(r, g, b)
	l := (high + low) / 2
	if high == low {
		return 0, 0, int(math.Round(l * 100))
	}
	d := high - low
	s := d / (1 - math.Abs(2*l-1))
	var h float64
	switch high {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return int(math.Round(h)) % 360, int(math.Round(s * 100)), int(math.Round(l * 100))
}

// The picker's magnifier: pickerCells pixels across, pickerCell DIPs each.
const (
	pickerCells             = 11
	pickerCell              = float32(17)
	pickerWidth             = 216
	pickerHeight            = 294
	pickerKeys              = "Up Down Left Right Shift+Up Shift+Down Shift+Left Shift+Right Enter Tab"
	pickerLoupeSize float32 = pickerCells * pickerCell
)

type colorPicker struct {
	window   *mygo.Window
	hook     uintptr
	callback uintptr
	done     chan struct{}
	position image.Point
	value    color.RGBA
	valid    bool
	placed   image.Rectangle
	loupe    *ui.Bitmap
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
	pickerSetPos  = pickerUser.NewProc("SetCursorPos")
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

// pick copies the color under the pointer in the chosen format and closes.
func (a *app) pick(p *colorPicker) {
	if a.picker != p {
		return
	}
	at := p.position
	p.window.Close()
	if !p.valid {
		a.notify(i18n.T("取色失败"), "")
		return
	}
	text := pickerFormat.text(p.value)
	if err := copyTextToClipboard(text); err != nil {
		a.notify(i18n.T("取色失败"), err.Error())
		return
	}
	a.showCopiedPill(i18n.T("已复制 ")+text, at)
}

func (a *app) beginColorPicker() {
	if a.selection != nil || a.keyDialog != nil || a.picker != nil {
		return
	}
	a.closeTranslation()
	a.closeQuickPanel()
	p := &colorPicker{done: make(chan struct{})}
	a.picker = p
	p.callback = syscall.NewCallback(func(code int32, msg uintptr, data unsafe.Pointer) uintptr {
		if code >= 0 && (msg == 0x0201 || msg == 0x0204) {
			event := (*mouseHookData)(data)
			pos := image.Pt(int(event.X), int(event.Y))
			col, ok := screenColor(pos)
			mygo.RunOnMain(func() {
				if a.picker != p {
					return
				}
				if msg == 0x0201 {
					p.position, p.value, p.valid = pos, col, ok
					a.pick(p)
				} else {
					p.window.Close()
				}
			})
			return 1
		}
		v, _, _ := pickerNext.Call(0, uintptr(code), msg, uintptr(data))
		return v
	})
	p.hook, _, _ = pickerHook.Call(14, p.callback, 0, 0)
	if p.hook == 0 {
		a.picker = nil
		a.notify(i18n.T("取色失败"), i18n.T("无法监听鼠标"))
		return
	}
	p.window = mygo.NewWindow(mygo.WindowOptions{Title: "ClipRecorder · Color", Width: pickerWidth, Height: pickerHeight, Hidden: true, Frameless: true, Panel: true, AlwaysOnTop: true, SkipTaskbar: true, DisableResize: true, Transparent: true, Content: ui.View(func(c *ui.Context) { p.view(c) })})
	disableWindowAnimation(p.window)
	p.window.SetIgnoreMouseEvents(true)
	keys := strings.Fields(pickerKeys)
	p.window.OnClosed(func() {
		close(p.done)
		pickerUnhook.Call(p.hook)
		mygo.GlobalShortcut.Unregister("Escape")
		for _, key := range keys {
			mygo.GlobalShortcut.Unregister(key)
		}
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
	// The picker never has the focus, so its keys are global while it shows:
	// arrows move the pointer by one pixel (ten with Shift), Enter copies and
	// Tab switches the format.
	for _, key := range keys {
		key := key
		_ = mygo.GlobalShortcut.Register(key, func() {
			if a.picker != p {
				return
			}
			step := 1
			if strings.HasPrefix(key, "Shift+") {
				step = 10
			}
			switch strings.TrimPrefix(key, "Shift+") {
			case "Up":
				p.moveCursor(0, -step)
			case "Down":
				p.moveCursor(0, step)
			case "Left":
				p.moveCursor(-step, 0)
			case "Right":
				p.moveCursor(step, 0)
			case "Enter":
				a.pick(p)
				return
			case "Tab":
				pickerFormat = (pickerFormat + 1) % 3
			}
			p.update()
		})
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

func (p *colorPicker) moveCursor(dx, dy int) {
	var pt struct{ X, Y int32 }
	pickerCursor.Call(uintptr(unsafe.Pointer(&pt)))
	pickerSetPos.Call(uintptr(int(pt.X)+dx), uintptr(int(pt.Y)+dy))
}

func (p *colorPicker) update() {
	var pt struct{ X, Y int32 }
	ok, _, _ := pickerCursor.Call(uintptr(unsafe.Pointer(&pt)))
	if ok == 0 {
		return
	}
	pos := image.Pt(int(pt.X), int(pt.Y))
	if !pos.In(p.placed) {
		half := pickerCells / 2
		area := image.Rect(pos.X-half, pos.Y-half, pos.X+half+1, pos.Y+half+1)
		if shot, err := capture.Snapshot(area); err == nil {
			i := half*shot.Stride + half*4
			p.value = color.RGBA{shot.Pix[i], shot.Pix[i+1], shot.Pix[i+2], 255}
			p.valid = true
			if p.loupe == nil {
				p.loupe = ui.NewBitmap(shot).Pixelated()
			} else {
				p.loupe.Update(shot)
			}
		} else if c, valid := screenColor(pos); valid {
			p.value, p.valid = c, true
		}
	}
	p.position = pos
	scale := windowScale(p.window)
	w, h, gap := int(pickerWidth*scale), int(pickerHeight*scale), int(22*scale)
	next := pickerPlacement(pos, capture.Desktop(), w, h, gap)
	if next != p.placed {
		p.placed = next
		placePhysical(p.window, next)
	}
	p.window.Invalidate()
}

func (p *colorPicker) view(c *ui.Context) {
	toolTheme(c)
	root := ui.Column(c).Fill().Padding(12).Gap(10).Radius(panelRadius).Background(ui.RGBA(26, 31, 38, 0.97)).Border(1, ui.RGBA(255, 255, 255, 0.14))
	root.Children(func() {
		loupe := ui.Box(c).Size(pickerLoupeSize, pickerLoupeSize).Radius(controlRadius).Clip().Background(ui.RGB(0, 0, 0))
		loupe.Draw(func(painter *ui.Painter, r ui.Rect) {
			if p.loupe != nil {
				painter.Image(p.loupe, r, ui.FillBox)
			}
			for i := 1; i < pickerCells; i++ {
				o := float32(i) * pickerCell
				painter.Fill(ui.Rect{X: r.X + o, Y: r.Y, W: 1, H: r.H}, ui.RGBA(0, 0, 0, 0.18), 0)
				painter.Fill(ui.Rect{X: r.X, Y: r.Y + o, W: r.W, H: 1}, ui.RGBA(0, 0, 0, 0.18), 0)
			}
			center := float32(pickerCells/2) * pickerCell
			cell := ui.Rect{X: r.X + center, Y: r.Y + center, W: pickerCell, H: pickerCell}
			painter.Stroke(cell, ui.RGB(0, 0, 0), 0, 3)
			painter.Stroke(cell, ui.RGB(255, 255, 255), 0, 1.5)
		})
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(36, 36).Radius(controlRadius).Background(ui.RGB(p.value.R, p.value.G, p.value.B)).Border(1, ui.RGBA(255, 255, 255, 0.3))
			ui.Column(c).Gap(2).MinWidth(0).Children(func() {
				ui.Text(c, pickerFormat.text(p.value)).Font(latinFont).FontSize(14).FontWeight(600).TextColor(ink).SingleLine()
				ui.Text(c, fmt.Sprintf("%d, %d", p.position.X, p.position.Y)).Font(latinFont).FontSize(11).TextColor(muted).SingleLine()
			})
		})
		ui.Text(c, i18n.T("单击或 Enter 复制\nTab 换格式 · 方向键微调")).FontSize(11).TextColor(muted)
	})
}
