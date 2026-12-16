package main

import (
	"image"
	"log"
	"os"
	"path/filepath"
	"time"

	"cliprecorder/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

// The result card is the one place every capture reports to: a thumbnail
// and what can be done next, in the corner of the screen, for a few seconds.
// It never takes the focus and does nothing on its own; what used to happen
// behind the user's back (opening Explorer, overwriting the clipboard with a
// path) is now a button on it.

type resultKind int

const (
	resultShot resultKind = iota
	resultVideo
	resultGIF
)

type resultCardOptions struct {
	kind  resultKind
	title string
	// path is the saved file; empty when a shot was only copied.
	path  string
	thumb image.Image
	// shot is the finished image of a screenshot, for pinning and saving.
	shot image.Image
}

type resultCard struct {
	opts     resultCardOptions
	window   *mygo.Window
	thumb    *ui.Bitmap
	deadline time.Time
	message  string
}

const (
	resultCardWidth, resultCardHeight = 360, 106
	resultCardLife                    = 6 * time.Second
)

func (a *app) closeResultCard() {
	if a.resultCard != nil {
		w := a.resultCard.window
		a.resultCard = nil
		w.Close()
	}
}

func (a *app) showResultCard(opts resultCardOptions) {
	a.closeResultCard()
	r := &resultCard{opts: opts, deadline: time.Now().Add(resultCardLife)}
	if opts.thumb != nil {
		r.thumb = ui.NewBitmap(thumbnail(opts.thumb, 160, 112))
	}
	a.resultCard = r
	r.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "ClipRecorder", Width: resultCardWidth, Height: resultCardHeight, Hidden: true,
		Frameless: true, Panel: true, AlwaysOnTop: true, SkipTaskbar: true, DisableResize: true, Transparent: true,
		Content: ui.View(func(c *ui.Context) { a.resultCardView(c, r) }),
	})
	disableWindowAnimation(r.window)
	r.window.OnClosed(func() {
		if a.resultCard == r {
			a.resultCard = nil
		}
	})
	placeInCorner(r.window, workAreaAtCursor(), resultCardWidth, resultCardHeight, 16)
	r.window.ShowInactive()
}

// thumbnail scales img to fit w×h, keeping its aspect ratio.
func thumbnail(img image.Image, w, h int) *image.RGBA {
	b := img.Bounds()
	if b.Empty() {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	scale := min(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()), 1)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

func (a *app) resultCardView(c *ui.Context, r *resultCard) {
	toolTheme(c)
	root := ui.Row(c).Fill().Padding(10).Gap(12).Radius(panelRadius).AlignItems(ui.Center).
		Background(ui.RGBA(32, 36, 42, 0.97)).Border(1, ui.RGBA(255, 255, 255, 0.14))
	// The card waits while the pointer is on it, and then gives the user a
	// moment again after it leaves.
	if root.Hovered() {
		r.deadline = time.Now().Add(resultCardLife / 2)
	}
	if wait := time.Until(r.deadline); wait <= 0 {
		mygo.RunOnMain(func() {
			if a.resultCard == r {
				a.closeResultCard()
			}
		})
	} else {
		c.After(min(wait, 500*time.Millisecond))
	}
	root.Children(func() {
		thumb := ui.ButtonBase(c.Key("thumb")).Size(82, 84).Radius(controlRadius).Shrink(0).Cursor(ui.CursorPointer).
			Background(ui.RGBA(0, 0, 0, 0.3)).Clip().AlignItems(ui.Center).Justify(ui.Center).FocusRing(false)
		if r.opts.path != "" {
			thumb.Label(i18n.T("打开")).Tooltip(i18n.T("打开"))
		}
		thumb.Children(func() {
			if r.thumb != nil {
				ui.Image(c, r.thumb).Size(82, 84).Fit(ui.Contain).PassThrough()
			}
			if r.opts.kind != resultShot {
				ui.Box(c).Absolute().Size(26, 26).Radius(13).Background(ui.RGBA(0, 0, 0, 0.55)).PassThrough().Children(func() {
					ui.Row(c).Fill().AlignItems(ui.Center).Justify(ui.Center).PassThrough().Children(func() {
						ui.Icon(c, icon("video", true)).Size(14, 14).TextColor(ink).PassThrough()
					})
				})
			}
		})
		if thumb.Clicked() && r.opts.path != "" {
			if err := mygo.Shell.OpenPath(r.opts.path); err != nil {
				r.flash(i18n.T("打开失败"))
			}
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("checkmark_circle", true)).Size(16, 16).TextColor(ui.RGB(108, 203, 95))
				title := r.opts.title
				if r.message != "" {
					title = r.message
				}
				ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(ink).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if iconButtonSmall(c.Key("close"), "dismiss", i18n.T("关闭")).Clicked() {
					a.closeResultCard()
				}
			})
			detail := i18n.T("未保存文件")
			if r.opts.path != "" {
				detail = filepath.Base(r.opts.path)
			}
			ui.Text(c, detail).Font(latinFont).FontSize(11).TextColor(muted).SingleLine().Ellipsis("…").Tooltip(r.opts.path)
			ui.Row(c).Gap(2).Children(func() { a.resultActions(c, r) })
		})
	})
}

func (r *resultCard) flash(message string) {
	r.message = message
	r.deadline = time.Now().Add(resultCardLife / 2)
	r.window.Invalidate()
}

func (a *app) resultActions(c *ui.Context, r *resultCard) {
	path := r.opts.path
	hasFile := path != "" && fileExists(path)
	if r.opts.kind == resultShot {
		if r.opts.shot != nil && iconButton(c.Key("pin"), "pin", i18n.T("钉在屏幕上"), false).Clicked() {
			shot := r.opts.shot
			a.closeResultCard()
			a.pinShot(shot, image.Rectangle{})
			return
		}
		if r.opts.shot != nil && iconButton(c.Key("save"), "save", i18n.T("另存为…"), false).Clicked() {
			shot := r.opts.shot
			a.closeResultCard()
			a.saveShotAs(shot)
			return
		}
	} else {
		if hasFile && iconButton(c.Key("copy-file"), "document_copy", i18n.T("复制文件"), false).Clicked() {
			if err := copyFileToClipboard(path); err != nil {
				r.flash(i18n.T("复制失败"))
			} else {
				r.flash(i18n.T("文件已复制"))
			}
		}
		if hasFile && iconButton(c.Key("copy-path"), "copy", i18n.T("复制路径"), false).Clicked() {
			if err := copyTextToClipboard(path); err != nil {
				r.flash(i18n.T("复制失败"))
			} else {
				r.flash(i18n.T("路径已复制"))
			}
		}
	}
	if hasFile && iconButton(c.Key("folder"), "folder_open", i18n.T("在文件夹中显示"), false).Clicked() {
		if err := showInFolder(path); err != nil {
			log.Print(err)
			r.flash(i18n.T("打开文件夹失败"))
		}
	}
}

// iconButtonSmall is the 24 px variant for a card's close button.
func iconButtonSmall(c *ui.Context, name, label string) ui.Element {
	b := ui.ButtonBase(c).Size(24, 24).Radius(4).Cursor(ui.CursorPointer).FocusRing(false).Label(label).Tooltip(label).Shrink(0)
	color := muted
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.1))
		color = ink
	}
	b.Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).Justify(ui.Center).PassThrough().Children(func() {
			ui.Icon(c, icon(name, false)).Size(14, 14).TextColor(color).PassThrough()
		})
	})
	return b
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// showInFolder opens Explorer on the file's folder with the file selected.
func showInFolder(path string) error {
	mygo.Shell.ShowItemInFolder(path)
	return nil
}
