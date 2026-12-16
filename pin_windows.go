package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"cliprecorder/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// pinnedShot is a shot kept on top of every window, for reading from while
// typing elsewhere: drag it to move, scroll to zoom, double-click or Esc to
// close, right-click for copy and save.
type pinnedShot struct {
	window    *mygo.Window
	img       image.Image
	bitmap    *ui.Bitmap
	zoom      float64
	origin    image.Point // top-left in physical pixels
	zoomShown time.Time
	// onClose lets tests observe a close without a native window.
	onClose func()
}

func (a *app) pinShot(img image.Image, at image.Rectangle) {
	b := img.Bounds()
	if b.Empty() {
		return
	}
	p := &pinnedShot{img: img, bitmap: ui.NewBitmap(img), zoom: 1}
	if at.Empty() {
		work := workAreaAtCursor()
		w, h := min(b.Dx(), work.Dx()*3/4), min(b.Dy(), work.Dy()*3/4)
		p.zoom = min(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
		at = image.Rect(work.Min.X+(work.Dx()-w)/2, work.Min.Y+(work.Dy()-h)/2, 0, 0)
	}
	p.origin = at.Min
	p.window = mygo.NewWindow(mygo.WindowOptions{
		Title: i18n.T("ClipRecorder · 钉图"), Width: 200, Height: 200, Hidden: true,
		Frameless: true, AlwaysOnTop: true, SkipTaskbar: true, DisableResize: true, DisableMaximize: true,
		Content: ui.View(func(c *ui.Context) { a.pinView(c, p) }),
	})
	disableWindowAnimation(p.window)
	p.window.OnClosed(func() {
		for i, pin := range a.pins {
			if pin == p {
				a.pins = append(a.pins[:i], a.pins[i+1:]...)
				break
			}
		}
	})
	a.pins = append(a.pins, p)
	p.place()
	p.window.Show()
	p.window.Focus()
}

// place sizes the window to the image at the current zoom, keeping its
// top-left corner where the user left it.
func (p *pinnedShot) place() {
	b := p.img.Bounds()
	w, h := max(24, int(float64(b.Dx())*p.zoom)), max(24, int(float64(b.Dy())*p.zoom))
	if p.window.IsVisible() {
		// The window moves by dragging; follow it before resizing.
		p.origin = physicalWindowRect(p.window).Min
	}
	placePhysical(p.window, image.Rect(p.origin.X, p.origin.Y, p.origin.X+w, p.origin.Y+h))
}

func (p *pinnedShot) close() {
	if p.onClose != nil {
		p.onClose()
		return
	}
	if p.window != nil {
		p.window.Close()
	}
}

func (p *pinnedShot) setZoom(z float64) {
	p.zoom = min(4, max(0.1, z))
	p.zoomShown = time.Now()
	if p.window != nil {
		p.place()
		p.window.Invalidate()
	}
}

func (a *app) pinView(c *ui.Context, p *pinnedShot) {
	toolTheme(c)
	if c.Shortcut(0, ui.KeyEscape) {
		p.close()
		return
	}
	if c.Shortcut(ui.Ctrl, ui.KeyC) {
		a.copyPinned(p)
	}
	if c.Shortcut(ui.Ctrl, ui.KeyS) {
		a.saveShotAsFrom(p.img, p.window)
	}
	if c.Shortcut(ui.Ctrl, ui.KeyEqual) {
		p.setZoom(p.zoom * 1.25)
	}
	if c.Shortcut(ui.Ctrl, ui.KeyMinus) {
		p.setZoom(p.zoom / 1.25)
	}
	if c.Shortcut(ui.Ctrl, ui.Key0) {
		p.setZoom(1)
	}
	// Do not call DoubleClicked here: it marks the box clickable, which keeps
	// MyGo's DragWindow from starting a native window move on left-button down.
	// Double-click and wheel go through HandleInput instead.
	root := ui.Box(c).Fill().DragWindow().Cursor(ui.CursorMove).Border(1, ui.RGBA(185, 221, 246, 0.6))
	root.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputScroll:
			if ev.DY != 0 {
				if ev.DY < 0 {
					p.setZoom(p.zoom * 1.1)
				} else {
					p.setZoom(p.zoom / 1.1)
				}
				return true
			}
		case ui.InputPointerDown:
			if ev.Button == 0 && ev.Clicks >= 2 {
				p.close()
				return true
			}
		}
		return false
	})
	root.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T("复制")).Shortcut(ui.Ctrl, ui.KeyC).Chosen() {
			a.copyPinned(p)
		}
		if m.Item(i18n.T("另存为…")).Shortcut(ui.Ctrl, ui.KeyS).Chosen() {
			a.saveShotAsFrom(p.img, p.window)
		}
		m.Separator()
		if m.Item(i18n.T("原始大小")).Shortcut(ui.Ctrl, ui.Key0).Chosen() {
			p.setZoom(1)
		}
		m.Separator()
		if m.Item(i18n.T("关闭")).Shortcut(0, ui.KeyEscape).Chosen() {
			p.close()
		}
	})
	root.Draw(func(painter *ui.Painter, r ui.Rect) {
		painter.Image(p.bitmap, r, ui.FillBox)
	})
	root.Children(func() {
		if since := time.Since(p.zoomShown); since < 1200*time.Millisecond {
			c.After(1200*time.Millisecond - since)
			ui.Row(c).Absolute().Top(8).Right(8).Height(24).Padding(0, 9).Radius(12).AlignItems(ui.Center).
				Background(ui.RGBA(20, 25, 32, 0.85)).PassThrough().Children(func() {
				ui.Text(c, strconv.Itoa(int(p.zoom*100+0.5))+"%").Font(latinFont).FontSize(12).TextColor(ink).PassThrough()
			})
		}
	})
}

func (a *app) copyPinned(p *pinnedShot) {
	go func() {
		var out bytes.Buffer
		if err := png.Encode(&out, p.img); err == nil {
			err = copyShotToClipboard(p.img, out.Bytes(), "")
			if err != nil {
				a.notify(i18n.T("截图复制失败"), err.Error())
			}
		}
	}()
}

// saveShotAs asks where to save a shot, starting in the app's folder.
func (a *app) saveShotAs(img image.Image) { a.saveShotAsFrom(img, nil) }

func (a *app) saveShotAsFrom(img image.Image, parent *mygo.Window) {
	dir, _ := shotDir()
	name := "shot_" + time.Now().Format("20060102_150405") + ".png"
	saveImageAs(img, parent, i18n.T("保存截图"), filepath.Join(dir, name), func(_ string, err error) {
		if err != nil {
			a.notify(i18n.T("截图保存失败"), err.Error())
		}
	})
}

// saveImageAs shows the save dialog and writes img as PNG where the user
// chose. done runs on the main thread, with an empty path when cancelled.
// A parent keeps the dialog above an always-on-top window that asked for it.
func saveImageAs(img image.Image, parent *mygo.Window, title, defaultPath string, done func(path string, err error)) {
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: parent, Title: title, DefaultPath: defaultPath,
			Filters: []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}},
		})
		if err == nil && path != "" {
			if filepath.Ext(path) == "" {
				path += ".png"
			}
			var out bytes.Buffer
			if err = png.Encode(&out, img); err == nil {
				err = os.WriteFile(path, out.Bytes(), 0o644)
			}
		}
		mygo.RunOnMain(func() { done(path, err) })
	}()
}
