package main

import (
	"bytes"
	"cliprecorder/internal/i18n"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cliprecorder/internal/capture"
	"cliprecorder/internal/translation"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

type keyDialog struct {
	window       *mygo.Window
	key, message string
	resume       func()
}

func (a *app) beginTranslate() {
	if a.selection != nil || a.picker != nil {
		return
	}
	if a.keyDialog != nil {
		a.keyDialog.window.Focus()
		return
	}
	key, err := translation.LoadKey()
	if err != nil || key == "" {
		a.showKeyDialog(a.beginTranslate)
		return
	}
	a.beginSelection(false, true)
}

func (a *app) showKeyDialog(resume func()) {
	if a.keyDialog != nil {
		a.keyDialog.window.Focus()
		return
	}
	d := &keyDialog{resume: resume}
	a.keyDialog = d
	d.window = mygo.NewWindow(mygo.WindowOptions{Title: i18n.T("DeepSeek 翻译设置"), Width: 460, Height: 260, Hidden: true, AlwaysOnTop: true, DisableResize: true,
		Content: ui.View(func(c *ui.Context) {
			toolTheme(c)
			ui.Column(c).Fill().Padding(24).Gap(14).Background(ui.RGB(25, 31, 38)).Children(func() {
				ui.Text(c, i18n.T("输入 DeepSeek API Key")).FontSize(18).FontWeight(600)
				ui.Text(c, i18n.T("密钥加密保存在本机。框选内容以图片发送给 DeepSeek 识别并翻译。")).FontSize(12).TextColor(muted)
				input := ui.TextInput(c, &d.key).Password().Placeholder("DeepSeek API Key").AutoFocus().Height(38).FillWidth()
				if d.message != "" {
					ui.Text(c, d.message).FontSize(12).TextColor(ui.RGB(255, 160, 160))
				}
				ui.Row(c).Gap(10).Children(func() {
					if toolButton(c, i18n.T("确认并保存"), true, strings.TrimSpace(d.key) != "").Clicked() || input.Submitted() {
						if err := translation.SaveKey(d.key); err != nil {
							d.message = err.Error()
							d.window.Invalidate()
							return
						}
						d.key = ""
						d.window.Close()
						if d.resume != nil {
							d.resume()
						}
					}
					if toolButton(c, i18n.T("取消"), false, true).Clicked() {
						d.window.Close()
					}
				})
			})
		}),
	})
	d.window.OnClosed(func() {
		d.key = ""
		if a.keyDialog == d {
			a.keyDialog = nil
		}
	})
	d.window.Show()
	d.window.Focus()
}

// The overlay keeps the selection's own pixels, so a hairline frame marks
// where the translated region ends.
const translationBorderWidth = float32(2)

// translationHint is how long, after the translation appears, the overlay
// tells how to compare it with the source.
const translationHint = 3 * time.Second

type translationOverlay struct {
	window       *mygo.Window
	toolbar      *mygo.Window
	message      string
	messageUntil time.Time
	saving       bool
	cancel       context.CancelFunc
	image        *image.RGBA
	scale        float64
	// source is the selection as captured, shown while translating and
	// while the pointer is held down; result has its English erased and
	// lines are the Chinese set over it.
	source *ui.Bitmap
	result *ui.Bitmap
	lines  []placedLine
	// reader lists the translation on a plain sheet when it could not be
	// placed over the screenshot (no Windows OCR, nothing matched).
	reader []translation.Block
	blocks []translation.Block
	status string
	failed bool
	shown  time.Time
}

func (a *app) closeTranslation() {
	if a.translation != nil {
		a.translation.window.Close()
	}
}

func (a *app) translateSelection(s *selection) {
	r := s.physicalRect()
	if r.Empty() || a.selection != s {
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		copy(img.Pix[y*img.Stride:y*img.Stride+r.Dx()*4], s.snapshot.Pix[(r.Min.Y+y)*s.snapshot.Stride+r.Min.X*4:(r.Min.Y+y)*s.snapshot.Stride+r.Max.X*4])
	}
	s.window.Close()
	a.startTranslation(img, r.Add(s.desktop.Min))
}

func (a *app) startTranslation(img *image.RGBA, screenRect image.Rectangle) {
	if a.selection != nil || a.translation != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	o := &translationOverlay{image: img, cancel: cancel, status: i18n.T("正在翻译…"), scale: 1, source: ui.NewBitmap(img)}
	a.translation = o
	o.window = mygo.NewWindow(mygo.WindowOptions{Title: i18n.T("ClipRecorder · 翻译"), Width: max(1, screenRect.Dx()), Height: max(1, screenRect.Dy()), Hidden: true, Frameless: true, Panel: true,
		AlwaysOnTop: true, SkipTaskbar: true, DisableResize: true, DisableShadow: true, BackgroundColor: "#ffffff", Content: ui.View(func(c *ui.Context) { o.view(c) })})
	disableWindowAnimation(o.window)
	placePhysical(o.window, screenRect)
	o.scale = windowScale(o.window)
	o.window.OnClosed(func() {
		cancel()
		if o.toolbar != nil {
			o.toolbar.Close()
			o.toolbar = nil
		}
		mygo.GlobalShortcut.Unregister("Escape")
		if a.translation == o {
			a.translation = nil
		}
	})
	o.window.Show()
	o.window.Focus()
	// Esc must close the overlay even when another window has the focus, so it
	// is registered as a global shortcut for as long as the overlay lives.
	if err := mygo.GlobalShortcut.Register("Escape", func() { a.closeTranslation() }); err != nil {
		log.Print("注册 Esc 关闭翻译失败: ", err)
	}

	// Windows OCR finds where every word is while the model reads and
	// translates; both run at once, so placing the text costs no extra wait.
	type recognized struct {
		lines []translation.OCRLine
		err   error
	}
	ocr := make(chan recognized, 1)
	go func() {
		lines, err := translation.Recognize(ctx, img)
		ocr <- recognized{lines, err}
	}()
	go func() {
		// The model shrinks images to roughly this budget itself, so sending
		// more pixels only makes the upload slower.
		payload := modelImage(img)
		jpegData, err := encodeJPEG(payload)
		var blocks []translation.Block
		if err == nil {
			var key string
			key, err = translation.LoadKey()
			if err == nil {
				blocks, err = (translation.Client{}).TranslateImage(ctx, key, jpegData, a.nativeLanguage)
			}
		}
		var erased *image.RGBA
		var regions []translation.Region
		if err == nil {
			if words := <-ocr; words.err != nil {
				log.Print("本机文字识别失败，改为列出译文: ", words.err)
			} else {
				erased, regions = translation.Plan(img, blocks, words.lines)
			}
		}
		mygo.RunOnMain(func() {
			if a.translation != o {
				return
			}
			if errors.Is(err, translation.ErrInvalidKey) {
				o.window.Close()
				a.showKeyDialog(func() { a.startTranslation(img, screenRect) })
				return
			}
			if err != nil {
				o.status, o.failed = i18n.T("翻译未完成：")+err.Error(), true
				o.window.Invalidate()
				return
			}
			o.apply(blocks, erased, regions)
			o.window.Invalidate()
			a.showTranslationToolbar(o, screenRect)
		})
	}()
}

// showTranslationToolbar stays outside the result whenever the desktop has room.
func (a *app) showTranslationToolbar(o *translationOverlay, rect image.Rectangle) {
	hintWidth := float32(0)
	for _, label := range []string{"按 ESC 退出"} {
		w, _ := ui.ShapeText(i18n.T(label), ui.Font{Family: uiFont, Size: 12}, 0).Size()
		hintWidth = max(hintWidth, w+20)
	}
	minWidth := hintWidth + 24 + translationButtonWidth("复制原文", 118) + translationButtonWidth("复制译文", 118) + translationButtonWidth("保存", 86) + 16
	width := max(int(math.Ceil(float64(minWidth))), int(math.Ceil(float64(rect.Dx())/max(o.scale, 0.01))))
	height := int(math.Ceil(float64(rect.Dy()) / max(o.scale, 0.01)))
	o.toolbar = mygo.NewFlyout(mygo.FlyoutOptions{
		Parent: o.window, Anchor: mygo.Rectangle{Width: width, Height: height},
		Placement: mygo.PlacementBottomStart, Gap: 6, Width: width, Height: 84,
		Hidden: true, Content: ui.View(func(c *ui.Context) { a.translationToolbarView(c, o, rect) }),
	})
	o.toolbar.ShowInactive()
}

func translationButtonWidth(label string, minimum float32) float32 {
	w, _ := ui.ShapeText(i18n.T(label), ui.Font{Family: uiFont, Size: 13, Weight: 500}, 0).Size()
	return max(minimum, w+36)
}

// The hint shares the screenshot selection chip; the save control stands alone.
func (a *app) translationToolbarView(c *ui.Context, o *translationOverlay, rect image.Rectangle) {
	toolTheme(c)
	label := i18n.T("按 ESC 退出")
	layout := ui.ShapeText(label, ui.Font{Family: uiFont, Size: 12}, 0)
	width, _ := layout.Size()
	hintChipWithAlpha(c, ui.Rect{X: 0, Y: 12, W: width + 20, H: hintChipHeight}, label, 0.76)
	ui.Row(c).Absolute().Right(0).Top(8).Gap(8).Children(func() {
		if translationCopyButton(c, "复制原文").Clicked() {
			a.copyTranslationText(o, false)
		}
		if translationCopyButton(c, "复制译文").Clicked() {
			a.copyTranslationText(o, true)
		}
		if toolButton(c, i18n.T("保存"), true, !o.saving).Width(translationButtonWidth("保存", 86)).Clicked() {
			a.saveTranslation(o, rect)
		}
	})
	if !o.saving && o.message != "" && time.Now().Before(o.messageUntil) {
		translationMessage(c, o.message)
		c.After(time.Until(o.messageUntil))
	}
}

func translationCopyButton(c *ui.Context, label string) ui.Element {
	b := toolButton(c, i18n.T(label), true, true).Width(translationButtonWidth(label, 118))
	fill := ui.RGB(190, 229, 200)
	if b.Pressed() {
		fill = ui.RGB(135, 193, 151)
	} else if b.Hovered() {
		fill = ui.RGB(168, 215, 181)
	}
	return b.Background(fill).Border(1, ui.RGBA(255, 255, 255, 0.35))
}

func translationText(blocks []translation.Block, translated bool) string {
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		text := block.Src
		if translated {
			text = block.Text
		}
		if text = strings.TrimSpace(text); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

func (a *app) copyTranslationText(o *translationOverlay, translated bool) {
	if a.translation != o {
		return
	}
	if err := copyTextToClipboard(translationText(o.blocks, translated)); err != nil {
		o.showMessage(i18n.T("复制失败"))
		log.Print("复制翻译文字失败: ", err)
	} else {
		o.showMessage(i18n.T("已复制"))
	}
}

func (o *translationOverlay) showMessage(message string) {
	o.message = message
	o.messageUntil = time.Now().Add(2 * time.Second)
	o.toolbar.Invalidate()
}

func (a *app) saveTranslation(o *translationOverlay, rect image.Rectangle) {
	if o.saving || a.translation != o {
		return
	}
	o.saving = true
	o.shown = time.Time{} // Remove the temporary hint from the saved image.
	o.window.Invalidate()
	o.toolbar.Invalidate()
	// Hide the toolbar in case the selection fills the desktop and it overlaps.
	showWindow := user32.NewProc("ShowWindow")
	showWindow.Call(o.toolbar.NativeHandle(), 0)
	go func() {
		time.Sleep(200 * time.Millisecond)
		mygo.RunOnMain(func() {
			if a.translation != o {
				return
			}
			shot, err := capture.Snapshot(rect)
			if err == nil {
				path := filepath.Join(translationSaveDir(), "translate_"+time.Now().Format("20060102_150405.000000000")+"_translated.png")
				err = writePNG(path, shot)
			}
			o.saving = false
			if err != nil {
				o.showMessage(i18n.T("保存失败"))
				log.Print("保存翻译结果失败: ", err)
			} else {
				o.showMessage(i18n.T("已保存到下载目录"))
			}
			showWindow.Call(o.toolbar.NativeHandle(), 4)
			o.toolbar.Invalidate()
		})
	}()
}

// apply shows the translation: set over the screenshot when it could be
// placed, otherwise as a list.
func (o *translationOverlay) apply(blocks []translation.Block, erased *image.RGBA, regions []translation.Region) {
	o.status = ""
	o.blocks = blocks
	o.shown = time.Now()
	if erased == nil || len(regions) == 0 {
		o.reader = blocks
		return
	}
	o.result = ui.NewBitmap(erased)
	o.lines = layoutRegions(regions, float32(max(o.scale, 0.01)))
}

func (o *translationOverlay) view(c *ui.Context) {
	if c.Shortcut(0, ui.KeyEscape) {
		o.window.Close()
		return
	}
	root := ui.Box(c).Fill().Background(ui.RGB(255, 255, 255)).Clip()
	if root.RightClicked() {
		o.window.Close()
		return
	}
	// Holding the pointer down shows the source, to compare.
	peek := root.Pressed()
	waiting := o.status != "" && !o.failed
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		if o.reader != nil && !peek {
			return
		}
		if o.result != nil && !peek {
			p.Image(o.result, r, ui.FillBox)
			for _, l := range o.lines {
				p.TextLayout(l.layout, l.x, l.y, l.color)
			}
		} else {
			p.Image(o.source, r, ui.FillBox)
		}
		if waiting {
			paintScan(p, r, time.Now())
		}
	})
	root.DrawOver(func(p *ui.Painter, r ui.Rect) {
		edge := ui.RGBA(0, 0, 0, 0.28)
		if waiting {
			edge = ui.RGBA(76, 154, 255, 0.85)
		}
		p.Stroke(r, edge, 0, translationBorderWidth)
	})
	root.Children(func() {
		switch {
		case o.reader != nil && !peek:
			o.readerView(c)
		case waiting:
			translationPill(c, o.status, false, ui.Center)
			c.After(16 * time.Millisecond) // the scan band moves
		case o.failed:
			translationPill(c, o.status+i18n.T(" · Esc 关闭"), true, ui.Center)
		case !peek && !o.shown.IsZero() && time.Since(o.shown) < translationHint:
			// Delay the hint briefly so it does not obscure the new result.
			if time.Since(o.shown) > 600*time.Millisecond {
				translationPill(c, i18n.T("按住鼠标查看原文 · Esc 关闭"), false, ui.End)
			}
			c.After(100 * time.Millisecond)
		}
	})
}

// translationMessage uses the same chip as the Esc hint, centred over the result.
func translationMessage(c *ui.Context, text string) {
	layout := ui.ShapeText(text, ui.Font{Family: uiFont, Size: 12}, 0)
	w, h := layout.Size()
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(4).Justify(ui.Center).PassThrough().Children(func() {
		ui.Box(c).Size(w+20, hintChipHeight).PassThrough().Draw(func(p *ui.Painter, box ui.Rect) {
			p.Fill(box, ui.RGBA(20, 25, 32, 0.76), 8)
			p.Stroke(box, ui.RGBA(255, 255, 255, 0.18), 8, 1)
			p.TextLayout(layout, box.X+10, box.Y+(box.H-h)/2, ui.RGB(255, 255, 255))
		})
	})
}

// paintScan sweeps a soft band of light down the selection while it is
// being read, like a scanner passing over it.
func paintScan(p *ui.Painter, r ui.Rect, now time.Time) {
	const period = 1600 * time.Millisecond
	phase := float32(now.UnixNano()%int64(period)) / float32(period)
	band := max(float32(36), r.H*0.12)
	center := r.Y - band + phase*(r.H+2*band)
	const strips = 24
	for i := 0; i < strips; i++ {
		t := (float32(i)+0.5)/strips*2 - 1 // -1..1 across the band
		alpha := 0.16 * (1 - t*t)
		y := center + t*band/2
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: band/strips + 0.5}, ui.RGBA(76, 154, 255, alpha), 0)
	}
	p.Fill(ui.Rect{X: r.X, Y: center - 0.5, W: r.W, H: 1}, ui.RGBA(76, 154, 255, 0.45), 0)
}

// translationPill is the small dark label of the overlay: progress, errors
// and the hint, at the bottom middle or the bottom right.
func translationPill(c *ui.Context, text string, alert bool, align ui.Align) {
	row := ui.Row(c).Absolute().Left(0).Right(0).Bottom(12).Padding(0, 12).Justify(align).PassThrough()
	row.Children(func() {
		pill := ui.Row(c).Height(30).Padding(0, 14).Gap(8).Radius(15).AlignItems(ui.Center).
			Background(ui.RGBA(20, 25, 32, 0.86)).Border(1, ui.RGBA(255, 255, 255, 0.14)).
			Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, 0.22)).PassThrough()
		pill.Children(func() {
			dot := ui.RGB(110, 178, 255)
			if alert {
				dot = ui.RGB(255, 126, 138)
			}
			ui.Box(c).Size(6, 6).Radius(3).Background(dot).PassThrough()
			ui.Text(c, text).Font(uiFont).FontSize(12.5).TextColor(ui.RGB(242, 245, 248)).PassThrough()
		})
	})
}

// readerView lists the translation on a plain sheet, for when it could not
// be placed over the screenshot.
func (o *translationOverlay) readerView(c *ui.Context) {
	ui.Column(c).Fill().Padding(18, 20).Gap(10).Children(func() {
		for _, b := range o.reader {
			weight := 400
			if b.Bold {
				weight = 700
			}
			ui.Text(c, b.Text).Font(translationFont).FontSize(14).FontWeight(weight).
				TextColor(ui.RGB(31, 35, 40)).FillWidth()
		}
	})
}

// translationSaveDir is the default destination for a manually saved result.
func translationSaveDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, "Downloads")
}

// modelPixelBudget is roughly the pixel count the model keeps after its own
// downscaling; sending more only slows the upload down.
const modelPixelBudget = 1_700_000

func modelImage(img *image.RGBA) *image.RGBA {
	b := img.Bounds()
	pixels := float64(b.Dx()) * float64(b.Dy())
	if pixels <= modelPixelBudget {
		return img
	}
	scale := math.Sqrt(modelPixelBudget / pixels)
	w := max(1, int(float64(b.Dx())*scale))
	h := max(1, int(float64(b.Dy())*scale))
	resized := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(resized, resized.Bounds(), img, b, draw.Src, nil)
	return resized
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil {
		return nil, fmt.Errorf(i18n.T("无法生成截图副本：%w"), err)
	}
	return buf.Bytes(), nil
}

func writePNG(path string, img image.Image) error {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return fmt.Errorf(i18n.T("无法生成翻译图片：%w"), err)
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
