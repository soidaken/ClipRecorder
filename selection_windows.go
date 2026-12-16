package main

import (
	"bytes"
	"cliprecorder/internal/capture"
	"cliprecorder/internal/i18n"
	"cliprecorder/internal/recording"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type selection struct {
	app                    *app
	window                 *mygo.Window
	record                 bool
	translate              bool
	ocr                    bool
	aspect                 int
	desktop                image.Rectangle
	snapshot               *image.RGBA
	bitmap                 *ui.Bitmap
	scale                  float64
	anchorX, anchorY       float32
	rect                   ui.Rect
	dragging, selected     bool
	options                recording.Options
	exportGIF              bool
	gifAvailable           bool
	hardwareChecked        bool
	hardwareNames          []string
	hardwareError          error
	probeParams            encoderParams
	probeRevision          uint64
	probeRunning           bool
	probeTimer             *time.Timer
	tool                   annotationTool
	annotations            []annotation
	primaryColor           ui.Color
	secondaryColor         ui.Color
	colorsInitialized      bool
	undoHistory            []annotationState
	redoHistory            []annotationState
	textDragStart          ui.Rect
	numberCount            int
	drawing                bool
	textEditing            bool
	textDraft              string
	textX, textY           float32
	textID                 int
	textDragging           bool
	textDragIndex          int
	textDragDX, textDragDY float32
	blurDraft              ui.Rect
	spotlightCornerSize    int
	spotlightCornerBitmap  *ui.Bitmap
	arrowPending           bool
	arrowInitialPressed    bool
	arrowStart, arrowEnd   [2]float32
	capturing              bool
	quality                shotQuality
	style                  shotStyle
	copyPath               bool
	pointerDown            bool
	moving                 bool
	moveDX, moveDY         float32
	// resizing drags the edges named by resizeEdges from resizeFrom.
	resizing    bool
	resizeEdges int
	resizeFrom  ui.Rect
	// windowRects are the snap targets in physical screen pixels, front to
	// back; hover is the one under the pointer while nothing is selected.
	windowRects []image.Rectangle
	hover       ui.Rect
	hoverOK     bool
	pointerX    float32
	pointerY    float32
	pointerIn   bool
	// Popovers of the toolbars.
	moreOpen, colorOpen, ratioOpen bool
}

type encoderParams struct {
	size    image.Point
	options recording.Options
}

// Resize handle edges.
const (
	edgeLeft = 1 << iota
	edgeRight
	edgeTop
	edgeBottom
)

// handleSize is the side of a resize handle; handleReach is how far from an
// edge a press still grabs it.
const (
	handleSize  = float32(7)
	handleReach = float32(6)
)

// applyPrefs starts the toolbars from the saved defaults.
func (s *selection) applyPrefs(p prefs) {
	s.options = p.recordOptions()
	s.quality, s.style, s.copyPath = p.ShotQuality, p.ShotStyle, p.ShotCopyPath
	if s.record {
		s.gifAvailable = gifAvailable()
	}
	s.exportGIF = p.RecordGIF && s.gifAvailable
}

// savePrefs writes the toolbar's current choices back as the defaults.
func (s *selection) savePrefs() {
	if s.app == nil {
		return
	}
	p := s.app.prefs
	p.ShotQuality, p.ShotStyle, p.ShotCopyPath = s.quality, s.style, s.copyPath
	p.RecordFPS, p.RecordQuality = s.options.FPS, s.options.Quality
	p.RecordSystemAudio, p.RecordMicrophone = s.options.SystemAudio, s.options.Microphone
	if s.gifAvailable {
		p.RecordGIF = s.exportGIF
	}
	s.app.setPrefs(p)
}

// Called after settings have handled input. Encoding itself is excluded from
// the key: the probe resolves whether hardware works for the other parameters.
func (s *selection) updateEncoderCheck() {
	if s.app == nil || s.window == nil || !s.selected || s.dragging || s.moving || s.resizing {
		return
	}
	opts := s.options
	opts.Encoding = recording.EncodingAuto
	r := s.physicalRect()
	params := encoderParams{image.Pt(r.Dx()/2*2, r.Dy()/2*2), opts}
	if params == s.probeParams {
		return
	}
	s.probeParams = params
	s.probeRevision++
	s.hardwareChecked, s.hardwareNames, s.hardwareError = false, nil, nil
	s.scheduleEncoderCheck()
}

func (s *selection) scheduleEncoderCheck() {
	if s.probeTimer != nil {
		s.probeTimer.Stop()
	}
	revision := s.probeRevision
	s.probeTimer = time.AfterFunc(300*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if s.app.selection != s || revision != s.probeRevision || s.probeRunning {
				return
			}
			s.probeRunning = true
			params := s.probeParams
			go func() {
				info, err := recording.ProbeEncoder(params.size.X, params.size.Y, params.options)
				mygo.RunOnMain(func() {
					s.probeRunning = false
					if s.app.selection != s {
						return
					}
					if revision != s.probeRevision {
						s.scheduleEncoderCheck()
						return
					}
					s.applyEncoderCheck(info, err)
					s.window.Invalidate()
				})
			}()
		})
	})
}

func (s *selection) applyEncoderCheck(info recording.EncoderInfo, err error) {
	s.hardwareChecked, s.hardwareError, s.hardwareNames = true, err, nil
	if err == nil && info.Hardware {
		s.hardwareNames = []string{info.Name}
	} else if s.options.Encoding == recording.EncodingHardware {
		s.options.Encoding = recording.EncodingSoftware
	}
}

// encoderUsesHardware reports which encoder the current parameters will use:
// auto prefers hardware, software is forced, hardware only when it passed.
func (s *selection) encoderUsesHardware() bool {
	if !s.hardwareChecked || s.hardwareError != nil {
		return false
	}
	switch s.options.Encoding {
	case recording.EncodingSoftware:
		return false
	case recording.EncodingHardware:
		return true
	default:
		return len(s.hardwareNames) > 0
	}
}

// editableRegion reports whether the region itself can be moved and
// resized: always while recording, and for shots when no tool is active.
func (s *selection) editableRegion() bool {
	return s.selected && !s.translate && !s.ocr && (s.record || s.tool == toolNone)
}

func (s *selection) desktopSize() (float32, float32) {
	return float32(s.desktop.Dx()) / float32(s.scale), float32(s.desktop.Dy()) / float32(s.scale)
}

// handleAt returns the edges a press at (x, y) grabs, or zero.
func (s *selection) handleAt(x, y float32) int {
	r := s.rect
	if x < r.X-handleReach || x > r.X+r.W+handleReach || y < r.Y-handleReach || y > r.Y+r.H+handleReach {
		return 0
	}
	edges := 0
	if abs(x-r.X) <= handleReach {
		edges |= edgeLeft
	} else if abs(x-(r.X+r.W)) <= handleReach {
		edges |= edgeRight
	}
	if abs(y-r.Y) <= handleReach {
		edges |= edgeTop
	} else if abs(y-(r.Y+r.H)) <= handleReach {
		edges |= edgeBottom
	}
	return edges
}

func handleCursor(edges int) ui.Cursor {
	switch edges {
	case edgeLeft, edgeRight:
		return ui.CursorResizeEW
	case edgeTop, edgeBottom:
		return ui.CursorResizeNS
	case edgeLeft | edgeTop, edgeRight | edgeBottom:
		return ui.CursorResizeNWSE
	default:
		return ui.CursorResizeNESW
	}
}

// resizeTo moves the grabbed edges to the pointer, never past the opposite
// edge and never off the desktop.
func (s *selection) resizeTo(x, y float32) {
	width, height := s.desktopSize()
	x, y = min(max(0, x), width), min(max(0, y), height)
	r := s.resizeFrom
	left, top, right, bottom := r.X, r.Y, r.X+r.W, r.Y+r.H
	const minimum = 10
	if s.resizeEdges&edgeLeft != 0 {
		left = min(x, right-minimum)
	}
	if s.resizeEdges&edgeRight != 0 {
		right = max(x, left+minimum)
	}
	if s.resizeEdges&edgeTop != 0 {
		top = min(y, bottom-minimum)
	}
	if s.resizeEdges&edgeBottom != 0 {
		bottom = max(y, top+minimum)
	}
	s.rect = ui.Rect{X: left, Y: top, W: right - left, H: bottom - top}
}

// nudge moves the region by whole logical pixels, or grows it with Shift.
func (s *selection) nudge(dx, dy float32, grow bool) {
	width, height := s.desktopSize()
	if grow {
		s.rect.W = min(max(10, s.rect.W+dx), width-s.rect.X)
		s.rect.H = min(max(10, s.rect.H+dy), height-s.rect.Y)
		return
	}
	s.rect.X = min(max(0, s.rect.X+dx), max(0, width-s.rect.W))
	s.rect.Y = min(max(0, s.rect.Y+dy), max(0, height-s.rect.H))
}

// updateHover finds the window, or else the monitor, under the pointer.
func (s *selection) updateHover(x, y float32) {
	p := image.Pt(s.desktop.Min.X+int(float64(x)*s.scale), s.desktop.Min.Y+int(float64(y)*s.scale))
	s.hoverOK = false
	for _, r := range s.windowRects {
		if p.In(r) {
			r = r.Sub(s.desktop.Min)
			scale := float32(s.scale)
			s.hover = ui.Rect{X: float32(r.Min.X) / scale, Y: float32(r.Min.Y) / scale, W: float32(r.Dx()) / scale, H: float32(r.Dy()) / scale}
			s.hoverOK = true
			return
		}
	}
}

func (s *selection) view(c *ui.Context) {
	toolTheme(c)
	s.initAnnotationColors()
	wasEditing := s.textEditing
	if s.capturing {
		// Copying: draw only the frozen screen and the edits, so the capture
		// holds no border, size chip or toolbar. Esc and right click are
		// ignored until the capture is done.
		clean := ui.Box(c).Fill()
		clean.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Image(s.bitmap, r, ui.FillBox)
			s.paintAnnotations(p)
		})
		return
	}
	popupOpen := s.moreOpen || s.colorOpen || s.ratioOpen
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case popupOpen:
			s.moreOpen, s.colorOpen, s.ratioOpen = false, false, false
		case s.arrowPending:
			s.arrowPending = false
		default:
			s.window.Close()
			return
		}
		c.Invalidate()
	}
	shotMode := !s.record && !s.translate && !s.ocr
	if s.selected && shotMode && !s.textEditing && !s.drawing && !s.textDragging {
		switch {
		case c.Shortcut(ui.Ctrl, ui.KeyZ):
			s.undoAnnotation()
			c.Invalidate()
		case c.Shortcut(ui.Ctrl, ui.KeyY):
			s.redoAnnotation()
			c.Invalidate()
		case c.Shortcut(ui.Ctrl, ui.KeyC):
			s.confirm()
			return
		case c.Shortcut(ui.Ctrl, ui.KeyS):
			s.saveAs()
			return
		case c.Shortcut(ui.Ctrl, ui.KeyP):
			s.pin()
			return
		}
	}
	if s.editableRegion() && !s.textEditing && !popupOpen && !s.moving && !s.resizing {
		for _, k := range []struct {
			key    ui.Key
			dx, dy float32
		}{{ui.KeyLeft, -1, 0}, {ui.KeyRight, 1, 0}, {ui.KeyUp, 0, -1}, {ui.KeyDown, 0, 1}} {
			if c.Shortcut(0, k.key) {
				s.nudge(k.dx, k.dy, false)
				c.Invalidate()
			} else if c.Shortcut(ui.Shift, k.key) {
				s.nudge(k.dx, k.dy, true)
				c.Invalidate()
			}
		}
	}
	root := ui.Box(c).Fill().Cursor(ui.CursorCrosshair)
	x, y, over := root.PointerPosition()
	s.pointerX, s.pointerY, s.pointerIn = x, y, over
	pressed := root.Pressed()
	// A press only counts where it started: dragging in from outside the
	// selection must not draw, place markers or start a new region.
	fresh := pressed && !s.pointerDown
	s.pointerDown = pressed
	if !s.selected && !s.dragging && over {
		s.updateHover(x, y)
	}
	edges := 0
	if s.editableRegion() && over && !s.moving && !s.resizing && !popupOpen {
		edges = s.handleAt(x, y)
	}
	switch {
	case s.resizing:
		root.Cursor(handleCursor(s.resizeEdges))
	case edges != 0:
		root.Cursor(handleCursor(edges))
	case s.moving || (s.editableRegion() && over && !popupOpen && s.insideSelection(x, y)):
		root.Cursor(ui.CursorMove)
	}
	switch {
	case s.resizing:
		if pressed {
			s.resizeTo(x, y)
		} else {
			s.resizing = false
			s.applyAspect()
		}
	case s.moving:
		if !pressed {
			s.moving = false
		} else {
			width, height := s.desktopSize()
			s.rect.X = min(max(0, x-s.moveDX), max(0, width-s.rect.W))
			s.rect.Y = min(max(0, y-s.moveDY), max(0, height-s.rect.H))
		}
	case popupOpen:
		// While a toolbar popover is open, clicks belong to it or dismiss it.
	case fresh && over && edges != 0:
		s.resizing, s.resizeEdges, s.resizeFrom = true, edges, s.rect
	case fresh && over && s.editableRegion() && s.insideSelection(x, y):
		// Dragging inside the chosen region moves it as a whole; edits stay
		// on the screen content they were drawn over.
		s.moving = true
		s.moveDX, s.moveDY = x-s.rect.X, y-s.rect.Y
	case s.selected && s.tool != toolNone && !s.record && (s.textDragging || s.arrowPending || s.drawing || s.insideSelection(x, y)):
		s.handleAnnotationInput(x, y, pressed, fresh)
	case s.dragging:
		if pressed {
			s.rect = ui.Rect{X: min(s.anchorX, x), Y: min(s.anchorY, y), W: abs(s.anchorX - x), H: abs(s.anchorY - y)}
		} else {
			s.dragging = false
			// A click without a drag takes the window under the pointer.
			if s.rect.W < 4 && s.rect.H < 4 && s.hoverOK {
				s.rect = s.hover
			}
			s.selected = s.rect.W >= 10 && s.rect.H >= 10
			if s.selected {
				s.applyAspect()
				if s.translate && s.app != nil {
					s.app.translateSelection(s)
					return
				}
				if s.ocr && s.app != nil {
					s.app.recognizeSelection(s)
					return
				}
			}
		}
	case fresh && over && !s.selected:
		s.anchorX, s.anchorY = x, y
		s.dragging = true
		s.resetAnnotations()
		s.rect = ui.Rect{X: x, Y: y}
	}
	if root.RightClicked() {
		s.window.Close()
		return
	}
	root.Draw(func(p *ui.Painter, r ui.Rect) { s.paint(p, r) })
	root.Children(func() {
		width, height := s.desktopSize()
		if !s.selected {
			if !s.dragging {
				text := i18n.T("拖动框选区域，单击选中窗口 · Esc 取消")
				switch {
				case s.record:
					text = i18n.T("拖动框选录制区域，单击选中窗口 · Esc 取消")
				case s.translate:
					text = i18n.T("拖动框选文字区域，松开后自动翻译 · Esc 取消")
				case s.ocr:
					text = i18n.T("拖动框选文字区域，松开后识别并复制 · Esc 取消")
				}
				ui.Row(c).Absolute().Bottom(24).Left(0).Right(0).Center().PassThrough().Children(func() {
					glassPanel(ui.Row(c).Padding(10, 18).PassThrough()).Children(func() {
						ui.Text(c, text).TextColor(ink).PassThrough()
					})
				})
			}
			return
		}
		if s.translate || s.ocr {
			return
		}
		if s.moving || s.resizing {
			return
		}
		if s.record {
			s.toolbarFrame(c, width, height, recordToolbarNatural, func() { s.recordToolbar(c) })
			return
		}
		s.toolbarFrame(c, width, height, shotToolbarNatural, func() { s.shotToolbar(c) })
		if s.textEditing {
			inputWidth := max(float32(20), s.rect.X+s.rect.W-s.textX)
			_, textHeight := annotationTextSize("文字")
			input := ui.TextInputBase(c.Key(fmt.Sprintf("annotation-text-%d", s.textID)), &s.textDraft).Absolute().Left(s.textX).Top(s.textY).Width(inputWidth).Height(textHeight).Font(uiFont).FontSize(22).FontWeight(700).TextColor(s.primaryColor).AutoFocus()
			input.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Clip(s.rect, 0, func() { drawOutlinedAnnotationText(p, s.textDraft, r.X, r.Y, false, s.primaryColor, s.secondaryColor) })
			})
			if input.Submitted() {
				s.commitText()
			}
		}
	})
	if s.selected && !s.translate && !wasEditing && !popupOpen && c.Shortcut(0, ui.KeyEnter) {
		s.confirm()
	}
}

// Natural widths of the toolbars, used to keep them on the desktop when the
// region sits near its left edge.
const (
	shotToolbarNatural   = float32(676)
	recordToolbarNatural = float32(720)
	toolbarHeight        = float32(44)
)

// toolbarFrame places a toolbar under the region, right-aligned with it, or
// above it where there is no room below, or inside it as a last resort.
func (s *selection) toolbarFrame(c *ui.Context, width, height, natural float32, build func()) {
	right := s.rect.X + s.rect.W
	rightInset := max(float32(8), min(width-right, width-natural-8))
	by := s.rect.Y + s.rect.H + 8
	if by+toolbarHeight > height-4 {
		by = s.rect.Y - toolbarHeight - 8
		if by < 4 {
			by = s.rect.Y + s.rect.H - toolbarHeight - 8
		}
	}
	ui.Row(c.Key("toolbar-frame")).Absolute().Left(8).Right(rightInset).Top(by).Height(toolbarHeight).Justify(ui.End).PassThrough().Children(func() {
		glassPanel(ui.Row(c.Key("toolbar")).Height(toolbarHeight).Padding(0, 6).Gap(2).AlignItems(ui.Center).Shrink(0)).Children(build)
	})
}

var shotTools = []annotationTool{toolMark, toolArrow, toolPen, toolText, toolNumber, toolBlur, toolBlackout, toolSpotlight}

func (s *selection) shotToolbar(c *ui.Context) {
	for _, tool := range shotTools {
		b := iconButtonWithTip(c.Key(fmt.Sprintf("tool-%d", tool)), toolIcon(tool), toolLabel(tool), toolTooltip(tool), s.tool == tool, true)
		if tool == toolNumber && s.numberCount > 0 {
			drawCountBadge(b, strconv.Itoa(s.numberCount))
		}
		if b.Clicked() {
			s.setTool(tool)
		}
	}
	toolbarSeparator(c)
	s.colorButton(c)
	toolbarSeparator(c)
	if iconButtonSized(c.Key("undo"), "arrow_undo", i18n.T("撤销")+"  Ctrl+Z", false, len(s.undoHistory) > 0 || s.arrowPending).Clicked() {
		s.undoAnnotation()
	}
	if iconButtonSized(c.Key("redo"), "arrow_redo", i18n.T("重做")+"  Ctrl+Y", false, len(s.redoHistory) > 0).Clicked() {
		s.redoAnnotation()
	}
	toolbarSeparator(c)
	more := iconButton(c.Key("more"), "more_horizontal", i18n.T("更多选项"), s.moreOpen)
	if more.Clicked() {
		s.moreOpen = !s.moreOpen
	}
	ui.PopoverBase(c.Key("more-popover"), more, &s.moreOpen, func(panel ui.Element) {
		popoverPanel(panel).Width(280)
		s.moreOptions(c)
	})
	toolbarSeparator(c)
	if iconButton(c.Key("cancel"), "dismiss", i18n.T("取消")+"  Esc", false).Clicked() {
		s.window.Close()
		return
	}
	if iconButton(c.Key("pin"), "pin", i18n.T("钉在屏幕上")+"  Ctrl+P", false).Clicked() {
		s.pin()
		return
	}
	if iconButton(c.Key("save"), "save", i18n.T("另存为…")+"  Ctrl+S", false).Clicked() {
		s.saveAs()
		return
	}
	if accentButton(c.Key("copy"), "checkmark", i18n.T("复制"), true).Tooltip(i18n.T("复制到剪贴板") + "  Enter").Clicked() {
		s.confirm()
	}
}

// moreOptions are the settings of the copy that matter less often than the
// tools: resolution, frame and whether the path goes along.
func (s *selection) moreOptions(c *ui.Context) {
	popoverLabel(c, i18n.T("图片质量"))
	quality := int(s.quality)
	choiceControl(c.Key("quality"), &quality, 0, i18n.T("低"), i18n.T("中"), i18n.T("高"))
	popoverLabel(c, i18n.T("样式"))
	style := int(s.style)
	choiceControl(c.Key("style"), &style, 0, i18n.T("原图"), i18n.T("浅色卡片"), i18n.T("深色卡片"))
	copyPath := s.copyPath
	ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(4, 0, 0, 0).Children(func() {
		labelBtn := ui.ButtonBase(c.Key("copy-path-label")).Grow(1).Justify(ui.Start).AlignItems(ui.Start).Cursor(ui.CursorPointer).FocusRing(false)
		labelBtn.Children(func() {
			ui.Column(c).Gap(2).PassThrough().Children(func() {
				ui.Text(c, i18n.T("同时复制文件路径")).FontSize(12).TextColor(ink).PassThrough()
				ui.Text(c, i18n.T("WPS、Excel 会因此粘贴成路径")).FontSize(11).TextColor(muted).PassThrough()
			})
		})
		if labelBtn.Clicked() {
			copyPath = !copyPath
		}
		ui.Switch(c.Key("copy-path"), &copyPath).Label(i18n.T("同时复制文件路径"))
	})
	if quality != int(s.quality) || style != int(s.style) || copyPath != s.copyPath {
		s.quality, s.style, s.copyPath = shotQuality(quality), shotStyle(style), copyPath
		s.savePrefs()
	}
}

// annotationPalette are the preset colors of the color button.
var annotationPalette = []ui.Color{
	ui.RGB(227, 66, 52), ui.RGB(245, 124, 0), ui.RGB(253, 216, 53), ui.RGB(67, 160, 71),
	ui.RGB(30, 136, 229), ui.RGB(142, 36, 170), ui.RGB(33, 33, 33), ui.RGB(250, 250, 250),
}

func (s *selection) colorButton(c *ui.Context) {
	b := ui.ButtonBase(c.Key("color")).Size(32, 32).Radius(controlRadius).Cursor(ui.CursorPointer).FocusRing(false).
		Label(i18n.T("颜色")).Tooltip(i18n.T("颜色"))
	if s.colorOpen {
		b.Background(ui.RGBA(185, 221, 246, 0.18))
	} else if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.09))
	}
	b.Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).Justify(ui.Center).PassThrough().Children(func() {
			ui.Box(c).Size(16, 16).Radius(8).Background(s.primaryColor).Border(2, ui.RGBA(255, 255, 255, 0.85)).PassThrough()
		})
	})
	if b.Clicked() {
		s.colorOpen = !s.colorOpen
	}
	ui.PopoverBase(c.Key("color-popover"), b, &s.colorOpen, func(panel ui.Element) {
		popoverPanel(panel)
		ui.Grid(c).Columns(4).Gap(8).Children(func() {
			for i, color := range annotationPalette {
				swatch := ui.ButtonBase(c.Key(fmt.Sprintf("swatch-%d", i))).Size(28, 28).Radius(14).Cursor(ui.CursorPointer).
					Background(color).Border(1, ui.RGBA(255, 255, 255, 0.25)).Label(fmt.Sprintf("#%02X%02X%02X", color.R, color.G, color.B))
				if s.primaryColor == color {
					swatch.Border(2, ink)
				}
				if swatch.Clicked() {
					s.setAnnotationColor(color)
					s.colorOpen = false
				}
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(6, 0, 0, 0).Children(func() {
			ui.Text(c, i18n.T("自定义")).FontSize(12).TextColor(muted).Grow(1)
			previous := s.primaryColor
			ui.ColorWell(c.Key("custom-color"), &s.primaryColor).Label(i18n.T("自定义颜色"))
			if s.primaryColor != previous {
				s.setAnnotationColor(s.primaryColor)
			}
		})
	})
}

// setAnnotationColor picks the edit color; the outline of text follows it,
// white around near-black and black around everything else.
func (s *selection) setAnnotationColor(color ui.Color) {
	s.primaryColor = color
	luminance := 0.2126*float64(color.R) + 0.7152*float64(color.G) + 0.0722*float64(color.B)
	if luminance < 60 {
		s.secondaryColor = ui.RGB(255, 255, 255)
	} else {
		s.secondaryColor = ui.RGB(0, 0, 0)
	}
}

func (s *selection) recordToolbar(c *ui.Context) {
	changed := false
	audio, mic := s.options.SystemAudio, s.options.Microphone
	toggleChip(c.Key("system-audio"), &s.options.SystemAudio, "speaker_2", i18n.T("系统声音"))
	toggleChip(c.Key("microphone"), &s.options.Microphone, "mic", i18n.T("麦克风"))
	changed = changed || audio != s.options.SystemAudio || mic != s.options.Microphone
	toolbarSeparator(c)
	fps := 1
	if s.options.FPS == 30 {
		fps = 0
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Tooltip(i18n.T("帧率")).Children(func() {
		choiceControl(c.Key("fps"), &fps, 0, "30", "60")
		ui.Text(c, "fps").Font(latinFont).FontSize(11).TextColor(muted)
	})
	if next := []int{30, 60}[fps]; next != s.options.FPS {
		s.options.FPS, changed = next, true
	}
	toolbarSeparator(c)
	quality := int(s.options.Quality)
	ui.Row(c).Tooltip(i18n.T("画质")).Children(func() {
		choiceControl(c.Key("record-quality"), &quality, 0, i18n.T("标准"), i18n.T("高清"), i18n.T("极清"))
	})
	if recording.Quality(quality) != s.options.Quality {
		s.options.Quality, changed = recording.Quality(quality), true
	}
	toolbarSeparator(c)
	s.ratioButton(c)
	if s.gifAvailable {
		gif := s.exportGIF
		toggleChip(c.Key("gif"), &s.exportGIF, "image", "GIF").Tooltip(i18n.T("录制不超过 12 秒时，同时导出 GIF"))
		changed = changed || gif != s.exportGIF
	}
	s.updateEncoderCheck()
	if s.hardwareChecked && s.hardwareError == nil {
		r := s.physicalRect()
		w, h := r.Dx()/2*2, r.Dy()/2*2
		detail := i18n.Tf("%d × %d · 目标 %.1f Mbps · H.264 High", w, h, float64(s.options.VideoBitrate(w, h))/1000000)
		if names := strings.Join(s.hardwareNames, i18n.ListSeparator()); names != "" {
			detail += "\n" + names
		}
		ui.Box(c).Width(4)
		encoderBadge(c, s.encoderUsesHardware(), detail)
	}
	toolbarSeparator(c)
	if iconButton(c.Key("cancel"), "dismiss", i18n.T("取消")+"  Esc", false).Clicked() {
		s.window.Close()
		return
	}
	label := i18n.T("开始录制")
	ready := s.hardwareChecked && s.hardwareError == nil
	tip := i18n.T("开始录制") + "  Enter"
	if !s.hardwareChecked {
		label = i18n.T("正在检测编码…")
	} else if s.hardwareError != nil {
		tip = i18n.T("当前参数无法编码，请调整选区或画质") + "\n" + s.hardwareError.Error()
	}
	if accentButton(c.Key("start"), "record", label, ready).Tooltip(tip).Clicked() {
		s.confirm()
	}
	if changed {
		s.savePrefs()
	}
}

func (s *selection) ratioButton(c *ui.Context) {
	label := i18n.T("自由比例")
	if s.aspect > 0 {
		label = recordingRatios[s.aspect-1].label
	}
	b := ui.ButtonBase(c.Key("ratio")).Height(32).Padding(0, 10).Gap(6).Radius(controlRadius).Cursor(ui.CursorPointer).
		FocusRing(false).AlignItems(ui.Center).Shrink(0).Label(i18n.T("比例")).Tooltip(i18n.T("比例"))
	if s.ratioOpen {
		b.Background(ui.RGBA(185, 221, 246, 0.18))
	} else if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.09))
	}
	b.Children(func() {
		ui.Icon(c, icon("rectangle_landscape", false)).Size(18, 18).TextColor(muted).PassThrough()
		ui.Text(c, label).Font(uiFont).FontSize(12).TextColor(ink).SingleLine().PassThrough()
	})
	if b.Clicked() {
		s.ratioOpen = !s.ratioOpen
	}
	ui.PopoverBase(c.Key("ratio-popover"), b, &s.ratioOpen, func(panel ui.Element) {
		popoverPanel(panel)
		s.aspectControl(c)
	})
}

// popoverPanel styles a toolbar popover: the toolbar's glass, a step away
// from the button that opened it.
func popoverPanel(panel ui.Element) ui.Element {
	return glassPanel(panel.Margin(6, 0, 6, 0).Padding(12).Gap(8))
}

func popoverLabel(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(12).TextColor(muted)
}

// drawCountBadge pins a small count to the corner of a tool button.
func drawCountBadge(b ui.Element, text string) {
	b.DrawOver(func(p *ui.Painter, r ui.Rect) {
		font := ui.Font{Family: latinFont, Size: 8, Weight: 700}
		layout := ui.ShapeText(text, font, 0)
		width, _ := layout.Size()
		pillW, pillH := max(width+5, 10), float32(10)
		pill := ui.Rect{X: r.X + r.W - pillW, Y: r.Y, W: pillW, H: pillH}
		p.Fill(ui.Rect{X: pill.X - 1.2, Y: pill.Y - 1.2, W: pill.W + 2.4, H: pill.H + 2.4}, ui.RGB(20, 26, 33), (pillH+2.4)/2)
		p.Fill(pill, markerColor, pillH/2)
		p.TextLayout(layout, pill.X+(pill.W-width)/2, pill.Y+pill.H/2-6, ui.RGB(255, 255, 255))
	})
}

// paint draws the frozen screen, the dim around the region, the region's
// frame and handles, the snap target, the edits and the magnifier.
func (s *selection) paint(p *ui.Painter, r ui.Rect) {
	p.Image(s.bitmap, r, ui.FillBox)
	dim := ui.RGBA(6, 10, 16, 0.38)
	box := s.rect
	if !s.dragging && !s.selected {
		if s.hoverOK && s.pointerIn {
			box = s.hover
		} else {
			p.Fill(r, dim, 0)
			s.paintLoupe(p, r)
			return
		}
	}
	p.Fill(ui.Rect{X: 0, Y: 0, W: r.W, H: box.Y}, dim, 0)
	p.Fill(ui.Rect{X: 0, Y: box.Y, W: box.X, H: box.H}, dim, 0)
	p.Fill(ui.Rect{X: box.X + box.W, Y: box.Y, W: max(0, r.W-box.X-box.W), H: box.H}, dim, 0)
	p.Fill(ui.Rect{X: 0, Y: box.Y + box.H, W: r.W, H: max(0, r.H-box.Y-box.H)}, dim, 0)
	p.Stroke(box, ui.RGBA(0, 0, 0, 0.55), 0, 3)
	if !s.dragging && !s.selected {
		// The snap target: a thicker accent frame, nothing else.
		p.Stroke(box, ice, 0, 2)
	} else {
		p.Stroke(box, ice, 0, 1)
	}
	if s.selected && s.editableRegion() && !s.moving {
		for _, x := range []float32{box.X, box.X + box.W/2, box.X + box.W} {
			for _, y := range []float32{box.Y, box.Y + box.H/2, box.Y + box.H} {
				if x == box.X+box.W/2 && y == box.Y+box.H/2 {
					continue
				}
				h := ui.Rect{X: x - handleSize/2, Y: y - handleSize/2, W: handleSize, H: handleSize}
				p.Fill(h, ui.RGB(255, 255, 255), 1.5)
				p.Stroke(h, ui.RGBA(0, 0, 0, 0.5), 1.5, 1)
			}
		}
	}
	// Size chip above the region.
	physical := s.physicalRect()
	if !s.selected && !s.dragging {
		physical = image.Rect(0, 0, int(math.Round(float64(box.W)*s.scale)), int(math.Round(float64(box.H)*s.scale)))
	}
	sizeLayout := ui.ShapeText(fmt.Sprintf("%d × %d", physical.Dx(), physical.Dy()), ui.Font{Family: latinFont, Size: 12, Weight: 600}, 0)
	sw, sh := sizeLayout.Size()
	chipY := box.Y - 30
	if chipY < 4 {
		chipY = box.Y + 6
	}
	chip := ui.Rect{X: box.X, Y: chipY, W: sw + 18, H: 22}
	p.Fill(chip, ui.RGBA(16, 22, 30, 0.92), 6)
	p.TextLayout(sizeLayout, chip.X+9, chip.Y+(22-sh)/2, ink)
	s.paintAnnotations(p)
	if s.dragging || s.resizing || !s.selected {
		s.paintLoupe(p, r)
	}
}

// Magnifier: loupeCells physical pixels across, each loupeCell DIPs wide.
const (
	loupeCells = 15
	loupeCell  = float32(8)
)

// paintLoupe magnifies the pixels around the pointer, with the exact
// position and color, for placing an edge on the right pixel.
func (s *selection) paintLoupe(p *ui.Painter, r ui.Rect) {
	if !s.pointerIn {
		return
	}
	px := int(float64(s.pointerX) * s.scale)
	py := int(float64(s.pointerY) * s.scale)
	bounds := s.snapshot.Bounds()
	if !image.Pt(px, py).In(bounds) {
		return
	}
	size := loupeCells * loupeCell
	infoH := float32(40)
	x, y := s.pointerX+22, s.pointerY+22
	if x+size > r.W-4 {
		x = s.pointerX - 22 - size
	}
	if y+size+infoH > r.H-4 {
		y = s.pointerY - 22 - size - infoH
	}
	frame := ui.Rect{X: x, Y: y, W: size, H: size + infoH}
	p.Shadow(frame, 6, 0, 4, 14, 0, ui.RGBA(0, 0, 0, 0.35))
	p.Fill(frame, ui.RGB(20, 25, 32), 6)
	half := loupeCells / 2
	sx := min(max(px-half, bounds.Min.X), bounds.Max.X-loupeCells)
	sy := min(max(py-half, bounds.Min.Y), bounds.Max.Y-loupeCells)
	view := ui.Rect{X: x, Y: y, W: size, H: size}
	p.Clip(view, 6, func() {
		p.ImageRegion(s.bitmap, ui.Rect{X: float32(sx), Y: float32(sy), W: loupeCells, H: loupeCells}, view, ui.ImageOptions{})
		// Cross hairs through the pointer's pixel.
		cx := x + float32(px-sx)*loupeCell
		cy := y + float32(py-sy)*loupeCell
		p.Fill(ui.Rect{X: x, Y: cy + loupeCell/2 - 0.5, W: size, H: 1}, ui.RGBA(185, 221, 246, 0.45), 0)
		p.Fill(ui.Rect{X: cx + loupeCell/2 - 0.5, Y: y, W: 1, H: size}, ui.RGBA(185, 221, 246, 0.45), 0)
		cell := ui.Rect{X: cx, Y: cy, W: loupeCell, H: loupeCell}
		p.Stroke(cell, ui.RGB(0, 0, 0), 0, 2)
		p.Stroke(cell, ui.RGB(255, 255, 255), 0, 1)
	})
	p.Stroke(frame, ui.RGBA(255, 255, 255, 0.18), 6, 1)
	i := (py-bounds.Min.Y)*s.snapshot.Stride + (px-bounds.Min.X)*4
	col := ui.RGB(s.snapshot.Pix[i], s.snapshot.Pix[i+1], s.snapshot.Pix[i+2])
	p.Fill(ui.Rect{X: x + 8, Y: y + size + 10, W: 20, H: 20}, col, 4)
	p.Stroke(ui.Rect{X: x + 8, Y: y + size + 10, W: 20, H: 20}, ui.RGBA(255, 255, 255, 0.3), 4, 1)
	hex := fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B)
	hexLayout := ui.ShapeText(hex, ui.Font{Family: latinFont, Size: 12, Weight: 600}, 0)
	posLayout := ui.ShapeText(fmt.Sprintf("%d, %d", s.desktop.Min.X+px, s.desktop.Min.Y+py), ui.Font{Family: latinFont, Size: 10}, 0)
	p.TextLayout(hexLayout, x+36, y+size+6, ink)
	p.TextLayout(posLayout, x+36, y+size+22, muted)
}

func abs(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

func (s *selection) physicalRect() image.Rectangle {
	scale := s.scale
	px := func(v float32) int { return int(math.Round(float64(v) * scale)) }
	r := image.Rect(px(s.rect.X), px(s.rect.Y), px(s.rect.X+s.rect.W), px(s.rect.Y+s.rect.H))
	return r.Intersect(s.snapshot.Bounds())
}

// cropSnapshot copies the region out of the frozen screen.
func (s *selection) cropSnapshot(rect image.Rectangle) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(img, img.Bounds(), s.snapshot, rect.Min, draw.Src)
	return img
}

func (s *selection) confirm() {
	s.commitText()
	if s.app.selection != s || !s.selected {
		return
	}
	if s.record {
		if !s.hardwareChecked || s.hardwareError != nil {
			return
		}
		rect := s.physicalRect()
		if rect.Empty() {
			return
		}
		thumb := s.cropSnapshot(rect)
		s.window.Close()
		opts := s.options
		if opts.Encoding == recording.EncodingAuto && len(s.hardwareNames) == 0 {
			opts.Encoding = recording.EncodingSoftware
		}
		s.app.record(rect.Add(s.desktop.Min), opts, s.exportGIF && s.gifAvailable, thumb)
		return
	}
	s.finish(func(img image.Image, _ image.Rectangle) { s.copyImage(img) })
}

// pin keeps the finished shot on top of the screen, where it was taken.
func (s *selection) pin() {
	s.finish(func(img image.Image, screen image.Rectangle) { s.app.pinShot(img, screen) })
}

// saveAs asks where to save the finished shot, framed as it would be copied.
func (s *selection) saveAs() {
	quality, style := s.quality, s.style
	s.finish(func(img image.Image, _ image.Rectangle) {
		s.app.saveShotAs(prepareCopy(img, quality, style != styleRaw, style == styleDarkCard))
	})
}

// finish closes the overlay and hands the finished shot, with its edits, to
// done on the main thread. Edits are captured as drawn, so pen strokes, blur
// and markers come along without a second rasterizer.
func (s *selection) finish(done func(img image.Image, screen image.Rectangle)) {
	s.commitText()
	if s.app.selection != s || !s.selected || s.capturing {
		return
	}
	rect := s.physicalRect()
	if rect.Empty() {
		return
	}
	screen := rect.Add(s.desktop.Min)
	if !s.hasAnnotations() {
		img := s.cropSnapshot(rect)
		s.window.Close()
		done(img, screen)
		return
	}
	s.capturing = true
	s.window.Invalidate()
	time.AfterFunc(160*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if !s.capturing {
				return
			}
			shot, err := capture.Snapshot(screen)
			s.capturing = false
			s.window.Close()
			if err != nil {
				s.app.notify(i18n.T("标注未能随截图复制"), err.Error())
				done(s.cropSnapshot(rect), screen)
				return
			}
			done(shot, screen)
		})
	})
}

func (s *selection) copyImage(img image.Image) {
	// The card look of a large shot takes a moment, so it runs with the
	// encoding off the main thread: the UI stays responsive meanwhile.
	quality, style, copyPath := s.quality, s.style, s.copyPath
	a := s.app
	saveFile := a != nil && a.prefs.ShotSaveFile
	go func() {
		copied := prepareCopy(img, quality, style != styleRaw, style == styleDarkCard)
		var out bytes.Buffer
		if err := png.Encode(&out, copied); err != nil {
			a.notify(i18n.T("截图复制失败"), err.Error())
			return
		}
		pngBytes := out.Bytes()
		path := ""
		if saveFile {
			if saved, err := saveShot(pngBytes); err != nil {
				a.notify(i18n.T("截图保存失败"), err.Error())
			} else {
				path = saved
			}
		}
		clipPath := path
		if !copyPath {
			clipPath = ""
		}
		if err := copyShotToClipboard(copied, pngBytes, clipPath); err != nil {
			a.notify(i18n.T("截图复制失败"), err.Error())
			return
		}
		mygo.RunOnMain(func() {
			a.showResultCard(resultCardOptions{kind: resultShot, title: i18n.T("已复制到剪贴板"), path: path, thumb: img, shot: img})
		})
	}()
}

// shotDir is where a copy of every confirmed shot is written.
func shotDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Pictures", "ClipRecorder")
	return dir, os.MkdirAll(dir, 0o755)
}

// saveShot writes the finished shot to the app's folder.
func saveShot(pngBytes []byte) (string, error) {
	dir, err := shotDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "shot_"+time.Now().Format("20060102_150405.000")+".png")
	if err := os.WriteFile(path, pngBytes, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// fileURI renders an absolute path as the file URL the clipboard formats use.
func fileURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// hintChipHeight is the height of the dark hint chips over captures.
const hintChipHeight = float32(28)

// hintChip shows a hint on one fixed dark chip. Blending the frozen page
// into it made it look like a light plate on white pages and like glass on
// dark ones; a constant colour reads the same everywhere.
func hintChip(c *ui.Context, r ui.Rect, text string) {
	hintChipWithAlpha(c, r, text, 0.92)
}

func hintChipWithAlpha(c *ui.Context, r ui.Rect, text string, alpha float32) {
	font := ui.Font{Family: uiFont, Size: 12}
	layout := ui.ShapeText(text, font, 0)
	_, textH := layout.Size()
	padding := float32(10)
	chip := ui.Box(c).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).PassThrough()
	chip.Draw(func(p *ui.Painter, box ui.Rect) {
		p.Fill(box, ui.RGBA(20, 25, 32, alpha), panelRadius)
		p.Stroke(box, ui.RGBA(255, 255, 255, 0.18), panelRadius, 1)
		p.TextLayout(layout, box.X+padding, box.Y+(box.H-textH)/2, ui.RGB(255, 255, 255))
	})
}
