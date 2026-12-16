package main

import (
	"cliprecorder/internal/i18n"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Annotation colors and sizes are fixed: the shot tools only need one pen, one
// blur strength and one marker size.
const (
	penWidth         = float32(5)
	markerRadius     = float32(12)
	blurCornerRadius = float32(8)
	// markCornerRadius and markWidth shape the red dashed region marker;
	// markDash and markGap are the length of each dash and of the space
	// between two, short so the outline reads as a fine dashed line.
	markCornerRadius = float32(10)
	markWidth        = float32(3)
	markDash         = float32(8)
	markGap          = float32(5)
	// Segoe UI bold digits at this size ink 8px below the layout top and are
	// 14px tall; centering the layout box would push them low, because the box
	// also reserves descender space.
	markerFontSize  = float32(20)
	markerInkTop    = float32(8)
	markerInkHeight = float32(14)
	// markerDigitGap is the spacing between the ink of neighbouring digits.
	// Digits are placed by ink rather than by advance width, so "12" reads as
	// one label centered in the circle.
	markerDigitGap  = float32(1.5)
	markerSmallSize = float32(13)
	// blurStrength is applied to the shortest side of the blur rectangle, so a
	// wider box does not blur more than a tall one.
	blurStrength = 0.075
	// blackoutShadowAngle is 335° in standard coordinates (right and slightly
	// down in screen space), cast as a hard 85%-black shadow 3 px away.
	blackoutShadowAngle  = 335.0
	blackoutShadowOffset = 3.0
)

var (
	// blurDraftColor outlines a blur box while it is dragged: bright yellow,
	// so it is not mistaken for the red marker.
	blurDraftColor      = ui.RGB(255, 214, 0)
	penColor            = ui.RGB(229, 57, 53)
	markerColor         = ui.RGB(229, 57, 53)
	blackoutColor       = ui.RGB(0, 0, 0)
	blackoutShadowColor = ui.RGBA(0, 0, 0, 0.85)
)

type annotationKind int

const (
	annotationPen annotationKind = iota
	annotationBlur
	annotationNumber
	annotationMark
	annotationText
	annotationArrow
	annotationSpotlight
	annotationBlackout
)

// annotation is one edit, stored in logical coordinates relative to the
// desktop, like selection.rect.
type annotation struct {
	kind               annotationKind
	points             [][2]float32
	rect               ui.Rect
	number             int
	blur               *ui.Bitmap
	text               string
	outside            bool
	blurArea           ui.Rect
	primary, secondary ui.Color
	hasColors          bool
}

func (s *selection) initAnnotationColors() {
	if !s.colorsInitialized {
		s.primaryColor, s.secondaryColor = ui.RGB(227, 66, 52), ui.RGB(0, 0, 0)
		s.colorsInitialized = true
	}
}

func (s *selection) coloredAnnotation(a annotation) annotation {
	s.initAnnotationColors()
	a.primary, a.secondary, a.hasColors = s.primaryColor, s.secondaryColor, true
	return a
}

func annotationColors(a annotation) (ui.Color, ui.Color) {
	if a.hasColors {
		return a.primary, a.secondary
	}
	return penColor, ui.RGB(0, 0, 0)
}

type annotationState struct {
	annotations []annotation
	numberCount int
}

func (s *selection) annotationState() annotationState {
	items := append([]annotation(nil), s.annotations...)
	for i := range items {
		items[i].points = append([][2]float32(nil), items[i].points...)
	}
	return annotationState{items, s.numberCount}
}

func (s *selection) saveAnnotationUndo() {
	s.undoHistory = append(s.undoHistory, s.annotationState())
	if len(s.undoHistory) > 50 {
		s.undoHistory = s.undoHistory[1:]
	}
	s.redoHistory = nil
}

func (s *selection) undoAnnotation() {
	if s.arrowPending {
		s.arrowPending = false
		return
	}
	if len(s.undoHistory) == 0 {
		return
	}
	s.redoHistory = append(s.redoHistory, s.annotationState())
	state := s.undoHistory[len(s.undoHistory)-1]
	s.undoHistory = s.undoHistory[:len(s.undoHistory)-1]
	s.annotations, s.numberCount = state.annotations, state.numberCount
}

func (s *selection) redoAnnotation() {
	if s.arrowPending || len(s.redoHistory) == 0 {
		return
	}
	s.undoHistory = append(s.undoHistory, s.annotationState())
	state := s.redoHistory[len(s.redoHistory)-1]
	s.redoHistory = s.redoHistory[:len(s.redoHistory)-1]
	s.annotations, s.numberCount = state.annotations, state.numberCount
}

type annotationTool int

const (
	toolNone annotationTool = iota
	toolPen
	toolBlur
	toolNumber
	toolMark
	toolText
	toolArrow
	toolSpotlight
	toolBlackout
)

func (s *selection) setTool(tool annotationTool) {
	s.commitText()
	if s.tool == tool {
		s.tool = toolNone
	} else {
		s.tool = tool
	}
	s.drawing = false
	s.textDragging = false
	s.blurDraft = ui.Rect{}
	s.arrowPending = false
	if s.window != nil {
		s.window.Invalidate()
	}
}

func (s *selection) resetAnnotations() {
	s.annotations = nil
	s.undoHistory, s.redoHistory = nil, nil
	s.textEditing = false
	s.textDragging = false
	s.textDraft = ""
	s.numberCount = 0
	s.blurDraft = ui.Rect{}
	s.drawing = false
	s.arrowPending = false
}

func (s *selection) hasAnnotations() bool { return len(s.annotations) > 0 }

func (s *selection) insideSelection(x, y float32) bool {
	return x >= s.rect.X && x <= s.rect.X+s.rect.W && y >= s.rect.Y && y <= s.rect.Y+s.rect.H
}

// handleAnnotationInput turns pointer activity into pen strokes, blur boxes and
// numbered markers while a tool is active.
func (s *selection) handleAnnotationInput(x, y float32, pressed, fresh bool) {
	s.initAnnotationColors()
	if s.tool == toolArrow {
		if s.arrowPending {
			s.arrowEnd = [2]float32{min(max(x, s.rect.X), s.rect.X+s.rect.W), min(max(y, s.rect.Y), s.rect.Y+s.rect.H)}
		}
		if fresh && s.insideSelection(x, y) {
			if !s.arrowPending {
				s.arrowStart, s.arrowEnd = [2]float32{x, y}, [2]float32{x, y}
				s.arrowPending = true
				s.arrowInitialPressed = true
			} else {
				s.commitArrow()
			}
		}
		if s.arrowPending && s.arrowInitialPressed && !pressed {
			s.arrowInitialPressed = false
			s.commitArrow()
		}
		return
	}
	if s.tool == toolText && s.textDragging {
		if !pressed {
			if s.annotations[s.textDragIndex].rect != s.textDragStart {
				end := s.annotations[s.textDragIndex].rect
				s.annotations[s.textDragIndex].rect = s.textDragStart
				s.saveAnnotationUndo()
				s.annotations[s.textDragIndex].rect = end
			}
			s.textDragging = false
			return
		}
		a := &s.annotations[s.textDragIndex]
		w, h := annotationTextSize(a.text)
		a.rect.X = min(max(x-s.textDragDX, s.rect.X), max(s.rect.X, s.rect.X+s.rect.W-w))
		a.rect.Y = min(max(y-s.textDragDY, s.rect.Y), max(s.rect.Y, s.rect.Y+s.rect.H-h))
		return
	}
	if fresh && !s.drawing && s.insideSelection(x, y) {
		if s.tool == toolText {
			s.commitText()
			for i := len(s.annotations) - 1; i >= 0; i-- {
				a := &s.annotations[i]
				if a.kind != annotationText {
					continue
				}
				w, h := annotationTextSize(a.text)
				if x >= a.rect.X-2 && x <= a.rect.X+w+2 && y >= a.rect.Y-2 && y <= a.rect.Y+h+2 {
					s.textDragging, s.textDragIndex = true, i
					s.textDragStart = a.rect
					s.textDragDX, s.textDragDY = x-a.rect.X, y-a.rect.Y
					return
				}
			}
			s.textX = min(x, max(s.rect.X, s.rect.X+s.rect.W-20))
			s.textY = min(y, max(s.rect.Y, s.rect.Y+s.rect.H-30))
			s.textEditing = true
			s.textID++
			return
		}
		s.drawing = true
		switch s.tool {
		case toolPen:
			s.saveAnnotationUndo()
			s.annotations = append(s.annotations, s.coloredAnnotation(annotation{kind: annotationPen, points: [][2]float32{{x, y}}}))
		case toolBlur, toolMark, toolSpotlight, toolBlackout:
			s.anchorX, s.anchorY = x, y
			s.blurDraft = ui.Rect{X: x, Y: y}
		case toolNumber:
			s.saveAnnotationUndo()
			s.numberCount++
			s.annotations = append(s.annotations, s.coloredAnnotation(annotation{kind: annotationNumber, number: s.numberCount, rect: s.markerRect(x, y)}))
		}
	}
	if !s.drawing {
		return
	}
	if pressed {
		switch s.tool {
		case toolPen:
			stroke := &s.annotations[len(s.annotations)-1]
			last := stroke.points[len(stroke.points)-1]
			if abs(x-last[0])+abs(y-last[1]) >= 1.5 {
				stroke.points = append(stroke.points, [2]float32{x, y})
			}
		case toolBlur, toolMark, toolSpotlight, toolBlackout:
			s.blurDraft = s.clampToSelection(ui.Rect{X: min(s.anchorX, x), Y: min(s.anchorY, y), W: abs(s.anchorX - x), H: abs(s.anchorY - y)})
		}
		return
	}
	s.drawing = false
	switch s.tool {
	case toolBlur:
		// Applied at once: Ctrl+Z takes it back, so there is nothing to confirm.
		if s.blurDraft.W >= 8 && s.blurDraft.H >= 8 {
			edit := annotation{kind: annotationBlur, rect: s.blurDraft}
			s.prepareBlur(&edit)
			s.saveAnnotationUndo()
			s.annotations = append(s.annotations, edit)
		}
	case toolSpotlight:
		box := s.clampToSelection(ui.Rect{X: min(s.anchorX, x), Y: min(s.anchorY, y), W: abs(s.anchorX - x), H: abs(s.anchorY - y)})
		if box.W >= 8 && box.H >= 8 {
			s.saveAnnotationUndo()
			edit := annotation{kind: annotationSpotlight, rect: box}
			if i := s.spotlightIndex(); i >= 0 {
				s.annotations[i] = edit
			} else {
				s.annotations = append(s.annotations, edit)
			}
		}
	case toolMark:
		// Any number of region markers, each kept where it was drawn.
		if s.blurDraft.W >= 8 && s.blurDraft.H >= 8 {
			s.saveAnnotationUndo()
			s.annotations = append(s.annotations, s.coloredAnnotation(annotation{kind: annotationMark, rect: s.blurDraft}))
		}
	case toolBlackout:
		if s.blurDraft.W >= 8 && s.blurDraft.H >= 8 {
			s.saveAnnotationUndo()
			s.annotations = append(s.annotations, annotation{kind: annotationBlackout, rect: s.blurDraft})
		}
	}
	s.blurDraft = ui.Rect{}
}

func (s *selection) commitArrow() {
	dx, dy := s.arrowEnd[0]-s.arrowStart[0], s.arrowEnd[1]-s.arrowStart[1]
	if dx*dx+dy*dy < 16 {
		return
	}
	s.saveAnnotationUndo()
	s.annotations = append(s.annotations, s.coloredAnnotation(annotation{kind: annotationArrow, points: [][2]float32{s.arrowStart, s.arrowEnd}}))
	s.arrowPending = false
	s.arrowInitialPressed = false
}

// commitText retains the draft as an annotation before changing tools or copying.
func (s *selection) commitText() {
	if !s.textEditing {
		return
	}
	if strings.TrimSpace(s.textDraft) != "" {
		s.saveAnnotationUndo()
		s.annotations = append(s.annotations, s.coloredAnnotation(annotation{kind: annotationText, text: s.textDraft, rect: ui.Rect{X: s.textX, Y: s.textY}}))
	}
	s.textDraft = ""
	s.textEditing = false
}

func (s *selection) clampToSelection(r ui.Rect) ui.Rect {
	x0 := max(r.X, s.rect.X)
	y0 := max(r.Y, s.rect.Y)
	x1 := min(r.X+r.W, s.rect.X+s.rect.W)
	y1 := min(r.Y+r.H, s.rect.Y+s.rect.H)
	if x1 < x0 {
		x1 = x0
	}
	if y1 < y0 {
		y1 = y0
	}
	return ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func (s *selection) markerRect(x, y float32) ui.Rect {
	r := markerRadius
	cx := min(max(x, s.rect.X+r), s.rect.X+s.rect.W-r)
	cy := min(max(y, s.rect.Y+r), s.rect.Y+s.rect.H-r)
	return ui.Rect{X: cx - r, Y: cy - r, W: 2 * r, H: 2 * r}
}

// prepareBlur blurs just this box: blurring the whole selection would stall
// the UI for hundreds of milliseconds on a 4K capture.
func (s *selection) prepareBlur(a *annotation) {
	scale := float32(s.scale)
	area := a.rect
	if a.outside {
		area = s.rect
	}
	a.blurArea = area
	r := image.Rect(
		int(math.Round(float64(area.X*scale))), int(math.Round(float64(area.Y*scale))),
		int(math.Round(float64((area.X+area.W)*scale))), int(math.Round(float64((area.Y+area.H)*scale))),
	).Intersect(s.snapshot.Bounds())
	if r.Empty() {
		return
	}
	crop := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	region := s.snapshot.SubImage(r).(*image.RGBA)
	for y := 0; y < r.Dy(); y++ {
		copy(crop.Pix[y*crop.Stride:y*crop.Stride+r.Dx()*4], region.Pix[y*region.Stride:y*region.Stride+r.Dx()*4])
	}
	sigma := float64(min(a.rect.W, a.rect.H)*scale) * blurStrength
	a.blur = ui.NewBitmap(blurRGBA(crop, sigma))
}

// blurRGBA approximates a Gaussian blur with three box passes per axis, which
// is fast enough to run once per selection.
func blurRGBA(src *image.RGBA, sigma float64) *image.RGBA {
	if sigma < 1 {
		sigma = 1
	}
	radius := int(math.Ceil(sigma))
	buf := image.NewRGBA(src.Bounds())
	copy(buf.Pix, src.Pix)
	tmp := image.NewRGBA(src.Bounds())
	for i := 0; i < 3; i++ {
		boxBlurHorizontal(buf, tmp, radius)
		boxBlurVertical(tmp, buf, radius)
	}
	return buf
}

func boxBlurHorizontal(src, dst *image.RGBA, radius int) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	window := radius*2 + 1
	for y := 0; y < h; y++ {
		row := y * src.Stride
		var r, g, b int
		for x := -radius; x <= radius; x++ {
			i := row + clampInt(x, 0, w-1)*4
			r += int(src.Pix[i])
			g += int(src.Pix[i+1])
			b += int(src.Pix[i+2])
		}
		for x := 0; x < w; x++ {
			i := row + x*4
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(r/window), uint8(g/window), uint8(b/window), 255
			out := row + clampInt(x-radius, 0, w-1)*4
			in := row + clampInt(x+radius+1, 0, w-1)*4
			r += int(src.Pix[in]) - int(src.Pix[out])
			g += int(src.Pix[in+1]) - int(src.Pix[out+1])
			b += int(src.Pix[in+2]) - int(src.Pix[out+2])
		}
	}
}

func boxBlurVertical(src, dst *image.RGBA, radius int) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	window := radius*2 + 1
	for x := 0; x < w; x++ {
		var r, g, b int
		for y := -radius; y <= radius; y++ {
			i := clampInt(y, 0, h-1)*src.Stride + x*4
			r += int(src.Pix[i])
			g += int(src.Pix[i+1])
			b += int(src.Pix[i+2])
		}
		for y := 0; y < h; y++ {
			i := y*src.Stride + x*4
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(r/window), uint8(g/window), uint8(b/window), 255
			out := clampInt(y-radius, 0, h-1)*src.Stride + x*4
			in := clampInt(y+radius+1, 0, h-1)*src.Stride + x*4
			r += int(src.Pix[in]) - int(src.Pix[out])
			g += int(src.Pix[in+1]) - int(src.Pix[out+1])
			b += int(src.Pix[in+2]) - int(src.Pix[out+2])
		}
	}
}

func clampInt(v, low, high int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

// paintAnnotations draws every edit above the frozen screen, clipped to the
// selection so nothing leaks into the dimmed area.
func (s *selection) paintAnnotations(p *ui.Painter) {
	// The live draft is all there is during the first drag, before anything is
	// committed, so it has to keep the painter going too.
	if len(s.annotations) == 0 && !s.arrowPending && !(s.drawing && (s.tool == toolBlur || s.tool == toolMark || s.tool == toolSpotlight || s.tool == toolBlackout)) {
		return
	}
	p.Clip(s.rect, 0, func() {
		if s.drawing && s.tool == toolSpotlight && s.blurDraft.W > 0 && s.blurDraft.H > 0 {
			s.paintSpotlight(p, s.blurDraft)
		} else if i := s.spotlightIndex(); i >= 0 {
			edit := s.annotations[i]
			s.paintSpotlight(p, edit.rect)
		}
		for _, a := range s.annotations {
			primary, secondary := annotationColors(a)
			switch a.kind {
			case annotationPen:
				if len(a.points) == 1 {
					pt := a.points[0]
					p.Fill(ui.Rect{X: pt[0] - penWidth/2, Y: pt[1] - penWidth/2, W: penWidth, H: penWidth}, primary, penWidth/2)
					continue
				}
				// Pointer events arrive a few milliseconds apart, so the raw
				// points are corners. A Catmull-Rom curve through them keeps the
				// stroke smooth without slowing the drawing down.
				p.StrokePath(smoothStroke(a.points), penWidth, primary)
			case annotationBlur:
				paintBlur(p, a)
			case annotationBlackout:
				drawBlackout(p, a.rect)

			case annotationMark:
				drawDashedRoundedRect(p, a.rect, markCornerRadius, markWidth, markDash, markGap, primary)
			case annotationText:
				drawOutlinedAnnotationText(p, a.text, a.rect.X, a.rect.Y, true, primary, secondary)
			case annotationArrow:
				if len(a.points) == 2 {
					drawAnnotationArrow(p, a.points[0], a.points[1], primary)
				}
			case annotationNumber:
				// Red badge with a bold white number: highest contrast the
				// selection can carry, readable at a glance.
				p.Shadow(a.rect, markerRadius, 0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.28))
				p.Fill(a.rect, primary, markerRadius)
				drawMarkerDigits(p, a)
			}
		}
		if s.arrowPending {
			drawAnnotationArrow(p, s.arrowStart, s.arrowEnd, s.primaryColor)
		}
		if s.drawing && s.blurDraft.W > 0 {
			switch s.tool {
			case toolBlur:
				// The marker's dashed outline in yellow: it shows the area
				// without claiming it is already blurred.
				drawDashedRoundedRect(p, s.blurDraft, markCornerRadius, markWidth, markDash, markGap, blurDraftColor)
			case toolMark:
				drawDashedRoundedRect(p, s.blurDraft, markCornerRadius, markWidth, markDash, markGap, s.primaryColor)
			case toolBlackout:
				drawBlackout(p, s.blurDraft)
				p.Stroke(s.blurDraft, ui.RGBA(255, 255, 255, 0.45), 0, 1)
			}
		}
	})
}

const spotlightDimAlpha = 56 // 22% black

func spotlightFeatherPixels(box ui.Rect, scale float64) int {
	shortSide := float64(min(box.W, box.H)) * scale
	return min(120, max(1, int(math.Round(shortSide*0.55))))
}

func (s *selection) spotlightIndex() int {
	for i, edit := range s.annotations {
		if edit.kind == annotationSpotlight {
			return i
		}
	}
	return -1
}

// Paint the straight edges and radial corners in non-overlapping rectangles.
func (s *selection) paintSpotlight(p *ui.Painter, box ui.Rect) {
	scale := max(s.scale, 1)
	feather := spotlightFeatherPixels(box, scale)
	f := float32(float64(feather) / scale)
	// Center the soft transition around the drawn edge, leaving a clear core.
	inset := f * 0.55
	x, y := box.X+inset, box.Y+inset
	r, b := box.X+box.W-inset, box.Y+box.H-inset
	left, top, right, bottom := x-f, y-f, r+f, b+f
	clip := s.rect
	endX, endY := clip.X+clip.W, clip.Y+clip.H
	dim := ui.Color{A: spotlightDimAlpha}
	for _, cover := range []ui.Rect{
		{X: clip.X, Y: clip.Y, W: clip.W, H: top - clip.Y},
		{X: clip.X, Y: bottom, W: clip.W, H: endY - bottom},
		{X: clip.X, Y: top, W: left - clip.X, H: bottom - top},
		{X: right, Y: top, W: endX - right, H: bottom - top},
	} {
		if cover.W > 0 && cover.H > 0 {
			p.Fill(cover, dim, 0)
		}
	}
	var stops [9]ui.GradientStop
	for i := range stops {
		at := float32(i) / float32(len(stops)-1)
		stops[i] = ui.GradientStop{At: at, Color: ui.Color{A: spotlightAlpha(1 - float64(at))}}
	}
	for _, edge := range []struct {
		rect  ui.Rect
		angle float32
	}{
		{ui.Rect{X: x, Y: top, W: r - x, H: f}, 180},
		{ui.Rect{X: r, Y: y, W: f, H: b - y}, 270},
		{ui.Rect{X: x, Y: b, W: r - x, H: f}, 0},
		{ui.Rect{X: left, Y: y, W: f, H: b - y}, 90},
	} {
		p.FillGradient(edge.rect, ui.LinearGradient{Stops: stops[:], Angle: edge.angle}, 0)
	}
	corner := s.spotlightCorner(feather)
	p.ImageRegion(corner, ui.Rect{}, ui.Rect{X: left, Y: top, W: f, H: f}, ui.ImageOptions{FlipX: true, FlipY: true})
	p.ImageRegion(corner, ui.Rect{}, ui.Rect{X: r, Y: top, W: f, H: f}, ui.ImageOptions{FlipY: true})
	p.ImageRegion(corner, ui.Rect{}, ui.Rect{X: left, Y: b, W: f, H: f}, ui.ImageOptions{FlipX: true})
	p.ImageRegion(corner, ui.Rect{}, ui.Rect{X: r, Y: b, W: f, H: f}, ui.ImageOptions{})
}

func spotlightAlpha(distance float64) uint8 {
	t := min(1, max(0, distance))
	return uint8(math.Round(spotlightDimAlpha * t * t * (3 - 2*t)))
}

// Cache one corner and mirror it around the box as the user drags.
func (s *selection) spotlightCorner(size int) *ui.Bitmap {
	if size == s.spotlightCornerSize && s.spotlightCornerBitmap != nil {
		return s.spotlightCornerBitmap
	}
	corner := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			distance := math.Hypot(float64(x)+0.5, float64(y)+0.5)
			alpha := spotlightAlpha(distance / float64(size))
			corner.SetRGBA(x, y, color.RGBA{A: alpha})
		}
	}
	s.spotlightCornerBitmap = ui.NewBitmap(corner)
	s.spotlightCornerSize = size
	return s.spotlightCornerBitmap
}

func drawAnnotationArrow(p *ui.Painter, start, end [2]float32, color ui.Color) {
	dx, dy := end[0]-start[0], end[1]-start[1]
	length := float32(math.Hypot(float64(dx), float64(dy)))
	if length < 1 {
		return
	}
	ux, uy := dx/length, dy/length
	head := min(float32(22), length*0.7)
	width := head * 0.48
	baseX, baseY := end[0]-ux*head, end[1]-uy*head
	var shaft ui.Path
	shaft.MoveTo(start[0], start[1]).LineTo(baseX, baseY)
	p.StrokePath(&shaft, 4, color)
	var triangle ui.Path
	triangle.MoveTo(end[0], end[1]).LineTo(baseX-uy*width, baseY+ux*width).LineTo(baseX+uy*width, baseY-ux*width).Close()
	p.FillPath(&triangle, color)
}

// paintBlur uses the selection-wide blurred image for outside mode, clipped
// into four rectangles so the chosen interior remains untouched.
func paintBlur(p *ui.Painter, a annotation) {
	if a.blur == nil {
		return
	}
	w, h := a.blur.Size()
	src := ui.Rect{X: 0, Y: 0, W: float32(w), H: float32(h)}
	draw := func() { p.ImageRegion(a.blur, src, a.blurArea, ui.ImageOptions{}) }
	if !a.outside {
		p.Clip(a.rect, blurCornerRadius, draw)
		return
	}
	outer, inner := a.blurArea, a.rect
	pieces := []ui.Rect{
		{X: outer.X, Y: outer.Y, W: outer.W, H: inner.Y - outer.Y},
		{X: outer.X, Y: inner.Y + inner.H, W: outer.W, H: outer.Y + outer.H - inner.Y - inner.H},
		{X: outer.X, Y: inner.Y, W: inner.X - outer.X, H: inner.H},
		{X: inner.X + inner.W, Y: inner.Y, W: outer.X + outer.W - inner.X - inner.W, H: inner.H},
	}
	for _, r := range pieces {
		if r.W > 0 && r.H > 0 {
			p.Clip(r, 0, draw)
		}
	}
}

var annotationTextFont = ui.Font{Family: uiFont, Size: 22, Weight: 700}

func annotationTextSize(text string) (float32, float32) {
	return ui.ShapeText(text, annotationTextFont, 0).Size()
}

func drawOutlinedAnnotationText(p *ui.Painter, text string, x, y float32, fill bool, primary, secondary ui.Color) {
	layout := ui.ShapeText(text, annotationTextFont, 0)
	for i := 0; i < 16; i++ {
		angle := float64(i) * 2 * math.Pi / 16
		p.TextLayout(layout, x+2*float32(math.Cos(angle)), y+2*float32(math.Sin(angle)), secondary)
	}
	if fill {
		p.TextLayout(layout, x, y, primary)
	}
}

// toolIcon is the Fluent icon of a tool; the toolbar shows its filled
// weight while the tool is active.
func toolIcon(tool annotationTool) string {
	switch tool {
	case toolText:
		return "text_t"
	case toolPen:
		return "pen"
	case toolBlur:
		return "blur"
	case toolNumber:
		return "number_circle_1"
	case toolMark:
		return "rectangle_landscape"
	case toolSpotlight:
		return "spotlight"
	case toolArrow:
		return "arrow_up_right"
	case toolBlackout:
		return "square_shadow"
	}
	return "circle"
}

func toolLabel(tool annotationTool) string {
	switch tool {
	case toolText:
		return i18n.T("文字")
	case toolPen:
		return i18n.T("画笔")
	case toolBlur:
		return i18n.T("模糊")
	case toolNumber:
		return i18n.T("序号标记")
	case toolMark:
		return i18n.T("标记区域")
	case toolSpotlight:
		return i18n.T("聚光")
	case toolArrow:
		return i18n.T("箭头")
	case toolBlackout:
		return i18n.T("涂黑")
	}
	return ""
}

func toolTooltip(tool annotationTool) string {
	switch tool {
	case toolBlur:
		return i18n.T("模糊\n仅适合弱化画面，AI 可反推模糊文字；敏感信息请用涂黑")
	case toolBlackout:
		return i18n.T("涂黑\n彻底覆盖原像素，AI 无法还原；适合遮挡账号、密钥等敏感信息")
	}
	return toolLabel(tool)
}

// blackoutShadowDelta returns the (dx, dy) offset of the 335° drop shadow in
// screen coordinates (+X right, +Y down).
func blackoutShadowDelta() (float32, float32) {
	rad := blackoutShadowAngle * math.Pi / 180
	return float32(blackoutShadowOffset * math.Cos(rad)), float32(-blackoutShadowOffset * math.Sin(rad))
}

func drawBlackout(p *ui.Painter, r ui.Rect) {
	dx, dy := blackoutShadowDelta()
	p.Fill(ui.Rect{X: r.X + dx, Y: r.Y + dy, W: r.W, H: r.H}, blackoutShadowColor, 0)
	p.Fill(r, blackoutColor, 0)
}

// markerDigitInk is the ink box of each Segoe UI bold digit at markerFontSize:
// how far the ink starts from the drawing origin and how wide it is. Digits are
// drawn one by one from this table, so a label is spaced and centered by what
// the eye sees rather than by the font's advance width.
var markerDigitInk = [10]struct{ Left, Width float32 }{
	{0, 11}, {2, 6}, {1, 9}, {1, 9}, {0, 11},
	{1, 9}, {1, 10}, {1, 10}, {1, 10}, {1, 10},
}

type markerDigit struct {
	text  string
	left  float32
	width float32
}

func drawMarkerDigits(p *ui.Painter, a annotation) {
	text := strconv.Itoa(a.number)
	size := markerFontSize
	if len(text) > 2 {
		// Three digits would not fit the 24px circle.
		size = markerSmallSize
	}
	markerDigitLabel(p, text, a.rect.X+a.rect.W/2, a.rect.Y+a.rect.H/2, size, ui.RGB(255, 255, 255))
}

// markerDigitLabel draws digits centered by their ink, one digit at a time so
// "12" reads as one label instead of drifting off the circle.
func markerDigitLabel(p *ui.Painter, text string, cx, cy, size float32, color ui.Color) {
	ratio := size / markerFontSize
	gap := markerDigitGap * ratio
	digits := make([]markerDigit, 0, len(text))
	var total float32
	for _, r := range text {
		index := int(r - '0')
		if index < 0 || index > 9 {
			return
		}
		ink := markerDigitInk[index]
		digits = append(digits, markerDigit{text: string(r), left: ink.Left * ratio, width: ink.Width * ratio})
		total += ink.Width * ratio
	}
	if len(digits) == 0 {
		return
	}
	total += gap * float32(len(digits)-1)
	cursor := cx - total/2
	top := cy - markerInkTop*ratio - markerInkHeight*ratio/2
	font := ui.Font{Family: "Segoe UI", Size: size, Weight: 700}
	for _, d := range digits {
		layout := ui.ShapeText(d.text, font, 0)
		p.TextLayout(layout, cursor-d.left, top, color)
		cursor += d.width + gap
	}
}

// drawDashedRoundedRect strokes a dashed outline of width inside r, like a
// dashed border, with dashes of length dash and gaps of length gap. The
// painter's own dashes are always about three widths long; this one sets
// them freely. The spacing is evened out so the outline closes on a whole
// dash and gap.
func drawDashedRoundedRect(p *ui.Painter, r ui.Rect, radius, width, dash, gap float32, c ui.Color) {
	// Centre the stroke on a path inset by half its width, so it covers the
	// same band a border of that width would.
	r = ui.Rect{X: r.X + width/2, Y: r.Y + width/2, W: r.W - width, H: r.H - width}
	if r.W <= 0 || r.H <= 0 {
		return
	}
	radius = max(0, min(radius-width/2, min(r.W, r.H)/2))
	perimeter := 2*(r.W+r.H-4*radius) + 2*math.Pi*radius
	count := max(1, int(math.Round(float64(perimeter/(dash+gap)))))
	scale := perimeter / (float32(count) * (dash + gap))
	// Line caps reach half a width past both ends of each dash, so the
	// path is a width shorter than the dash meant to show.
	dash, step := max(0.5, dash*scale-width), (dash+gap)*scale
	// Short straight pieces follow the corners closely enough at these sizes.
	const sample = float32(1.5)
	for i := 0; i < count; i++ {
		start := float32(i) * step
		var path ui.Path
		x, y := roundedRectPoint(r, radius, start)
		path.MoveTo(x, y)
		for d := start + sample; d < start+dash; d += sample {
			x, y = roundedRectPoint(r, radius, d)
			path.LineTo(x, y)
		}
		x, y = roundedRectPoint(r, radius, start+dash)
		path.LineTo(x, y)
		p.StrokePath(&path, width, c)
	}
}

// roundedRectPoint maps a distance along the perimeter of a rounded rectangle,
// clockwise from the top left corner, to a point on it.
func roundedRectPoint(r ui.Rect, radius, d float32) (float32, float32) {
	arc := math.Pi * radius / 2
	top, right, bottom, left := r.W-2*radius, r.H-2*radius, r.W-2*radius, r.H-2*radius
	segments := []struct {
		length float32
		at     func(t float32) (float32, float32)
	}{
		{top, func(t float32) (float32, float32) { return r.X + radius + t, r.Y }},
		{arc, func(t float32) (float32, float32) {
			a := float64(t/radius) - math.Pi/2
			return r.X + r.W - radius + radius*float32(math.Cos(a)), r.Y + radius + radius*float32(math.Sin(a))
		}},
		{right, func(t float32) (float32, float32) { return r.X + r.W, r.Y + radius + t }},
		{arc, func(t float32) (float32, float32) {
			a := float64(t / radius)
			return r.X + r.W - radius + radius*float32(math.Cos(a)), r.Y + r.H - radius + radius*float32(math.Sin(a))
		}},
		{bottom, func(t float32) (float32, float32) { return r.X + r.W - radius - t, r.Y + r.H }},
		{arc, func(t float32) (float32, float32) {
			a := float64(t/radius) + math.Pi/2
			return r.X + radius + radius*float32(math.Cos(a)), r.Y + r.H - radius + radius*float32(math.Sin(a))
		}},
		{left, func(t float32) (float32, float32) { return r.X, r.Y + r.H - radius - t }},
		{arc, func(t float32) (float32, float32) {
			a := float64(t/radius) + math.Pi
			return r.X + radius + radius*float32(math.Cos(a)), r.Y + radius + radius*float32(math.Sin(a))
		}},
	}
	for _, segment := range segments {
		if d < segment.length {
			return segment.at(d)
		}
		d -= segment.length
	}
	return r.X + radius, r.Y
}

// smoothStroke turns sampled pen points into quadratic curves through the mid
// points of the samples. Unlike a Catmull-Rom spline it never overshoots the
// points, so a fast drag reads as one smooth line and a sharp corner is only
// rounded, not ballooned.
func smoothStroke(points [][2]float32) *ui.Path {
	path := &ui.Path{}
	path.MoveTo(points[0][0], points[0][1])
	if len(points) == 2 {
		path.LineTo(points[1][0], points[1][1])
		return path
	}
	for i := 1; i < len(points)-1; i++ {
		midX := (points[i][0] + points[i+1][0]) / 2
		midY := (points[i][1] + points[i+1][1]) / 2
		path.QuadTo(points[i][0], points[i][1], midX, midY)
	}
	last := points[len(points)-1]
	path.LineTo(last[0], last[1])
	return path
}
