package main

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func testSelection() *selection {
	snap := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			g := uint8(40 + (x+y)%40)
			snap.SetRGBA(x, y, color.RGBA{g, g, g + 10, 255})
		}
	}
	return &selection{
		desktop:  image.Rect(0, 0, 400, 300),
		snapshot: snap,
		bitmap:   ui.NewBitmap(snap),
		scale:    1,
		selected: true,
		rect:     ui.Rect{X: 50, Y: 40, W: 300, H: 200},
	}
}

func TestAnnotationUndoRedoAndNewEdit(t *testing.T) {
	s := testSelection()
	s.tool = toolNumber
	s.handleAnnotationInput(100, 100, true, true)
	s.handleAnnotationInput(100, 100, false, false)
	s.tool = toolPen
	s.handleAnnotationInput(110, 110, true, true)
	s.handleAnnotationInput(120, 120, true, false)
	s.handleAnnotationInput(120, 120, false, false)
	s.undoAnnotation()
	if len(s.annotations) != 1 || s.numberCount != 1 {
		t.Fatal("undo should remove the entire stroke")
	}
	s.undoAnnotation()
	if len(s.annotations) != 0 || s.numberCount != 0 {
		t.Fatal("undo should restore marker numbering")
	}
	s.redoAnnotation()
	s.redoAnnotation()
	if len(s.annotations) != 2 || len(s.annotations[1].points) != 2 {
		t.Fatal("redo should restore the full stroke")
	}
	s.undoAnnotation()
	s.tool = toolNumber
	s.handleAnnotationInput(140, 120, true, true)
	s.handleAnnotationInput(140, 120, false, false)
	s.redoAnnotation()
	if len(s.annotations) != 2 || s.annotations[1].number != 2 {
		t.Fatal("a new edit should discard redo history and continue numbering")
	}
}

func TestAnnotationUndoTextMoveAndBlurPreview(t *testing.T) {
	s := testSelection()
	s.textEditing, s.textDraft, s.textX, s.textY = true, "文字", 100, 100
	s.commitText()
	original := s.annotations[0].rect
	s.tool = toolText
	s.handleAnnotationInput(102, 102, true, true)
	s.handleAnnotationInput(150, 140, true, false)
	s.handleAnnotationInput(150, 140, false, false)
	moved := s.annotations[0].rect
	if moved == original {
		t.Fatal("text did not move")
	}
	s.undoAnnotation()
	if s.annotations[0].rect != original {
		t.Fatal("undo did not restore the text position")
	}
	s.redoAnnotation()
	if s.annotations[0].rect != moved {
		t.Fatal("redo did not restore the moved position")
	}
}

func TestArrowTwoClicksPreviewUndoRedo(t *testing.T) {
	s := testSelection()
	s.tool = toolArrow
	s.handleAnnotationInput(100, 100, true, true)
	s.handleAnnotationInput(100, 100, false, false)
	s.handleAnnotationInput(150, 120, false, false)
	if !s.arrowPending || len(s.annotations) != 0 || s.arrowEnd != [2]float32{150, 120} {
		t.Fatal("first click must begin a live preview without committing")
	}
	s.handleAnnotationInput(180, 140, true, true)
	if s.arrowPending || len(s.annotations) != 1 || s.annotations[0].kind != annotationArrow || s.annotations[0].points[1] != [2]float32{180, 140} {
		t.Fatal("second click must commit the arrow")
	}
	s.undoAnnotation()
	if len(s.annotations) != 0 {
		t.Fatal("undo must remove the arrow")
	}
	s.redoAnnotation()
	if len(s.annotations) != 1 {
		t.Fatal("redo must restore the arrow")
	}
	s.handleAnnotationInput(120, 100, true, true)
	s.undoAnnotation()
	if s.arrowPending || len(s.annotations) != 1 {
		t.Fatal("undo must first cancel the unfinished arrow")
	}
}

func TestAnnotationColorsStayWithEachEdit(t *testing.T) {
	s := testSelection()
	s.initAnnotationColors()
	if s.primaryColor != ui.RGB(227, 66, 52) || s.secondaryColor != ui.RGB(0, 0, 0) {
		t.Fatal("incorrect default colors")
	}
	s.primaryColor, s.secondaryColor = ui.RGB(30, 180, 90), ui.RGB(20, 50, 220)
	s.textEditing, s.textDraft = true, "文字"
	s.commitText()
	s.primaryColor, s.secondaryColor = ui.RGB(200, 90, 30), ui.RGB(0, 0, 0)
	s.tool = toolNumber
	s.handleAnnotationInput(100, 100, true, true)
	if s.annotations[0].primary != ui.RGB(30, 180, 90) || s.annotations[0].secondary != ui.RGB(20, 50, 220) || s.annotations[1].primary != s.primaryColor {
		t.Fatal("edits must retain the colors selected when created")
	}
	s.undoAnnotation()
	s.redoAnnotation()
	if s.annotations[1].primary != ui.RGB(200, 90, 30) {
		t.Fatal("redo must preserve the edit color")
	}
}

func TestArrowShaftRendersDiagonallyDuringPreviewAndAfterCommit(t *testing.T) {
	for _, preview := range []bool{true, false} {
		s := testSelection()
		s.tool = toolArrow
		s.handleAnnotationInput(100, 100, true, true)
		s.handleAnnotationInput(200, 200, true, false) // held movement
		if !preview {
			s.handleAnnotationInput(200, 200, false, false)
			if s.arrowPending || len(s.annotations) != 1 {
				t.Fatal("releasing a dragged arrow must commit it")
			}
		}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, ui.RGB(40, 40, 50), 0)
				s.paintAnnotations(p)
			})
		}, 400, 300)
		img := tt.Image()
		on := img.RGBAAt(140, 140)
		off := img.RGBAAt(140, 105)
		if on.R < 180 || on.G > 110 || off.R > 150 {
			t.Fatalf("preview=%v: expected diagonal shaft, on=%v off=%v", preview, on, off)
		}
	}
}

func TestNumberMarkersIncrement(t *testing.T) {
	s := testSelection()
	s.tool = toolNumber
	s.handleAnnotationInput(100, 100, true, true)
	s.handleAnnotationInput(100, 100, false, false)
	s.handleAnnotationInput(150, 120, true, true)
	s.handleAnnotationInput(150, 120, false, false)
	if s.numberCount != 2 || len(s.annotations) != 2 {
		t.Fatalf("markers: count %d, annotations %d", s.numberCount, len(s.annotations))
	}
	if s.annotations[0].number != 1 || s.annotations[1].number != 2 {
		t.Fatalf("numbers out of order: %+v", s.annotations)
	}
	first := s.annotations[0].rect
	if first.W != 2*markerRadius || first.X+first.W/2 != 100 {
		t.Fatalf("marker geometry wrong: %+v", first)
	}
}

func TestMarkersClampInsideSelection(t *testing.T) {
	s := testSelection()
	s.tool = toolNumber
	s.handleAnnotationInput(51, 41, true, true)
	s.handleAnnotationInput(51, 41, false, false)
	r := s.annotations[0].rect
	if r.X < s.rect.X || r.Y < s.rect.Y {
		t.Fatalf("marker spilled out of the selection: %+v", r)
	}
}

func TestPenCollectsStrokePoints(t *testing.T) {
	s := testSelection()
	s.tool = toolPen
	s.handleAnnotationInput(80, 80, true, true)
	s.handleAnnotationInput(110, 96, true, true)
	s.handleAnnotationInput(140, 120, true, true)
	s.handleAnnotationInput(140, 120, false, false)
	if len(s.annotations) != 1 || s.annotations[0].kind != annotationPen {
		t.Fatalf("pen stroke missing: %+v", s.annotations)
	}
	if got := len(s.annotations[0].points); got != 3 {
		t.Fatalf("pen points = %d, want 3", got)
	}
	if s.drawing {
		t.Fatal("pen must stop drawing on release")
	}
}

func TestBlurBoxAppliesAtOnce(t *testing.T) {
	s := testSelection()
	s.tool = toolBlur
	s.handleAnnotationInput(120, 90, true, true)
	s.handleAnnotationInput(260, 180, true, true)
	s.handleAnnotationInput(260, 180, false, false)
	if len(s.annotations) != 1 || s.annotations[0].kind != annotationBlur || s.annotations[0].blur == nil {
		t.Fatal("blur must apply on release, with nothing to confirm")
	}
	if box := s.annotations[0].rect; box.W != 140 || box.H != 90 {
		t.Fatalf("blur box = %+v", box)
	}
	s.undoAnnotation()
	if len(s.annotations) != 0 {
		t.Fatal("undo must take the blur back")
	}
}

func TestBlurSoftensDetail(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			v := uint8(0)
			if (x/4+y/4)%2 == 0 {
				v = 255
			}
			img.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	blurred := blurRGBA(img, 6)
	if variance(blurred) >= variance(img) {
		t.Fatalf("blur did not soften detail: %v >= %v", variance(blurred), variance(img))
	}
	flat := image.NewRGBA(image.Rect(0, 0, 20, 20))
	for i := range flat.Pix {
		flat.Pix[i] = 200
	}
	if got := blurRGBA(flat, 4).RGBAAt(10, 10); got.R != 200 || got.G != 200 || got.B != 200 {
		t.Fatalf("flat color changed: %+v", got)
	}
}

func variance(img *image.RGBA) float64 {
	var sum, sumSq float64
	n := 0
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			v := float64(img.RGBAAt(x, y).R)
			sum += v
			sumSq += v * v
			n++
		}
	}
	mean := sum / float64(n)
	return sumSq/float64(n) - mean*mean
}

func TestAnnotationsResetWithNewSelection(t *testing.T) {
	s := testSelection()
	s.tool = toolNumber
	s.handleAnnotationInput(100, 100, true, true)
	s.handleAnnotationInput(100, 100, false, false)
	s.handleAnnotationInput(140, 140, true, true)
	s.handleAnnotationInput(140, 140, false, false)
	s.tool = toolBlur
	s.handleAnnotationInput(120, 90, true, true)
	s.handleAnnotationInput(200, 160, false, false)
	s.resetAnnotations()
	if len(s.annotations) != 0 || s.numberCount != 0 {
		t.Fatalf("annotations survived a new selection: %+v", s)
	}
}

func TestAnnotationToolTogglesOff(t *testing.T) {
	s := testSelection()
	s.setTool(toolPen)
	if s.tool != toolPen {
		t.Fatal("pen not selected")
	}
	s.setTool(toolPen)
	if s.tool != toolNone {
		t.Fatal("second click must return to plain selection")
	}
}

// wideSelection is a region on a desktop wide enough for the whole toolbar.
func wideSelection() *selection {
	snap := solidShot(1400, 800, color.RGBA{255, 255, 255, 255})
	return &selection{desktop: snap.Bounds(), snapshot: snap, bitmap: ui.NewBitmap(snap), scale: 1,
		selected: true, rect: ui.Rect{X: 400, Y: 100, W: 700, H: 400}, quality: qualityMedium}
}

func TestShotToolbarTools(t *testing.T) {
	s := wideSelection()
	tt := ui.NewTester(s.view, 1400, 800)
	if !tt.HasText("复制") {
		t.Fatal("copy button missing")
	}
	for _, label := range []string{"标记区域", "箭头", "画笔", "文字", "序号标记", "模糊", "涂黑", "聚光"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("tool %q missing", label)
		}
	}
	if err := tt.Click("画笔"); err != nil {
		t.Fatal(err)
	}
	if s.tool != toolPen {
		t.Fatalf("pen button did not activate the tool: %v", s.tool)
	}
	if err := tt.Click("画笔"); err != nil {
		t.Fatal(err)
	}
	if s.tool != toolNone {
		t.Fatalf("pen button did not toggle off: %v", s.tool)
	}
}

func TestMarkersAndPenAreVisible(t *testing.T) {
	s := testSelection()
	s.tool = toolNumber
	s.handleAnnotationInput(200, 140, true, true)
	s.handleAnnotationInput(200, 140, false, false)
	s.tool = toolPen
	s.handleAnnotationInput(80, 200, true, true)
	s.handleAnnotationInput(200, 240, true, true)
	s.handleAnnotationInput(200, 240, false, false)
	tt := ui.NewTester(s.view, 400, 300)
	if p := tt.Image().RGBAAt(206, 140); p.R < 180 || p.G > 110 || p.B > 110 {
		t.Fatalf("marker is not red: %+v", p)
	}
	if p := tt.Image().RGBAAt(140, 220); p.R < 150 || p.G > 120 || p.B > 120 {
		t.Fatalf("pen stroke is not red: %+v", p)
	}
}

func TestMarkerIsRedWithWhiteDigits(t *testing.T) {
	s := testSelection()
	s.tool = toolNumber
	s.handleAnnotationInput(200, 140, true, true)
	s.handleAnnotationInput(200, 140, false, false)
	tt := ui.NewTester(s.view, 400, 300)
	white, red := 0, 0
	for y := 128; y < 152; y++ {
		for x := 188; x < 212; x++ {
			p := tt.Image().RGBAAt(x, y)
			if p.R > 240 && p.G > 240 && p.B > 240 {
				white++
			}
			if p.R > 180 && p.G < 110 && p.B < 110 {
				red++
			}
		}
	}
	if white == 0 {
		t.Fatal("marker digit is not white")
	}
	if red == 0 {
		t.Fatal("marker has no red background")
	}
}

func TestBlurBoxHasRoundedCorners(t *testing.T) {
	s := testSelection()
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			v := uint8(0)
			if (x/4+y/4)%2 == 0 {
				v = 255
			}
			s.snapshot.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	s.bitmap = ui.NewBitmap(s.snapshot)
	s.tool = toolBlur
	s.handleAnnotationInput(120, 90, true, true)
	s.handleAnnotationInput(260, 190, true, true)
	s.handleAnnotationInput(260, 190, false, false)
	box := s.annotations[0].rect
	tt := ui.NewTester(s.view, 400, 300)
	// The center is blurred, so the checker loses its contrast.
	center := tt.Image().RGBAAt(int(box.X+box.W/2), int(box.Y+box.H/2))
	if center.R < 90 || center.R > 165 {
		t.Fatalf("blur center not blurred: %+v", center)
	}
	// The sharp corner of the box stays outside the rounded corner radius.
	corner := tt.Image().RGBAAt(int(box.X), int(box.Y))
	if corner.R < 250 {
		t.Fatalf("rounded corner must leave the original pixel: %+v", corner)
	}
}

func TestMarkerDigitsLookCentered(t *testing.T) {
	for _, scale := range []float64{1, 1.5} {
		s := testSelection()
		s.scale = scale
		s.tool = toolNumber
		cx, cy := 200, 140
		for _, n := range []int{1, 8, 12, 25, 108} {
			s.annotations = nil
			s.numberCount = n
			s.handleAnnotationInput(float32(cx), float32(cy), true, true)
			s.handleAnnotationInput(float32(cx), float32(cy), false, false)
			tt := ui.NewTester(s.view, 400, 300)
			img := tt.Image()
			inkX0, inkY0, inkX1, inkY1 := 9999, 9999, -1, -1
			redX0, redY0, redX1, redY1 := 9999, 9999, -1, -1
			for y := cy - 30; y < cy+30; y++ {
				for x := cx - 30; x < cx+30; x++ {
					p := img.RGBAAt(x, y)
					if p.R > 250 && p.G > 250 && p.B > 250 {
						inkX0, inkY0 = min(inkX0, x), min(inkY0, y)
						inkX1, inkY1 = max(inkX1, x), max(inkY1, y)
					}
					if p.R > 180 && p.G < 90 && p.B < 70 {
						redX0, redY0 = min(redX0, x), min(redY0, y)
						redX1, redY1 = max(redX1, x), max(redY1, y)
					}
				}
			}
			if inkX1 < 0 || redX1 < 0 {
				t.Fatalf("scale %v: marker %d not rendered", scale, n)
			}
			inkCX, inkCY := float64(inkX0+inkX1)/2, float64(inkY0+inkY1)/2
			redCX, redCY := float64(redX0+redX1)/2, float64(redY0+redY1)/2
			if abs(float32(inkCX-redCX)) > 1.6 || abs(float32(inkCY-redCY)) > 1.6 {
				t.Fatalf("scale %v, marker %d: digits off center by (%.1f, %.1f)", scale, n, inkCX-redCX, inkCY-redCY)
			}
			if inkX0 <= redX0 || inkX1 >= redX1 || inkY0 <= redY0 || inkY1 >= redY1 {
				t.Fatalf("scale %v, marker %d: digits reach the circle edge (ink %d-%d, circle %d-%d)", scale, n, inkX0, inkX1, redX0, redX1)
			}
		}
	}
}

func TestDragInFromOutsideAddsNoMarker(t *testing.T) {
	s := testSelection()
	s.tool = toolNumber
	tt := ui.NewTester(s.view, 400, 300)
	tt.Press(20, 20)     // outside the region
	tt.Move(120, 120)    // dragged into it
	tt.Release(120, 120) // released inside
	if len(s.annotations) != 0 || s.numberCount != 0 {
		t.Fatalf("dragging in from outside must do nothing: %+v", s.annotations)
	}
	// A press that starts inside still places one.
	tt.Press(120, 120)
	tt.Release(120, 120)
	if s.numberCount != 1 {
		t.Fatalf("click inside must place a marker, got %d", s.numberCount)
	}
}

func TestDragInFromOutsideAddsNoBlurBox(t *testing.T) {
	s := testSelection()
	s.tool = toolBlur
	tt := ui.NewTester(s.view, 400, 300)
	tt.Press(20, 20)
	tt.Move(200, 160)
	tt.Release(200, 160)
	if len(s.annotations) != 0 {
		t.Fatalf("blur box must not appear from an outside drag: %+v", s.annotations)
	}
}

func TestBlurDraftUsesYellowDashedOutline(t *testing.T) {
	s := testSelection()
	s.tool = toolBlur
	tt := ui.NewTester(s.view, 400, 300)
	tt.Press(100, 80)
	tt.Move(300, 200)
	img := tt.Image()
	runs, lit := 0, 0
	was := false
	y := int(s.blurDraft.Y + markWidth/2)
	for x := 100; x <= 300; x++ {
		p := img.RGBAAt(x, y)
		yellow := p.R > 200 && p.G > 170 && p.B < 90
		if yellow && !was {
			runs++
		}
		if yellow {
			lit++
		}
		was = yellow
	}
	if lit == 0 {
		t.Fatal("no yellow outline drawn")
	}
	// Dashed like the marker: a dash and a gap every markDash+markGap pixels.
	span := s.blurDraft.W
	if want := int(span / (markDash + markGap)); runs < want-3 {
		t.Fatalf("outline is not densely dashed: %d dashes, want about %d", runs, want)
	}
}

func TestHintChipIsSolidAndReadable(t *testing.T) {
	s := testSelection()
	tt := ui.NewTester(s.view, 400, 300)
	// The size chip above the region carries the Esc hint.
	chip := ui.Rect{X: s.rect.X, Y: s.rect.Y - 32, W: 120, H: 24}
	if !tt.HasText("Esc 取消") && !hasWhitePixels(tt, 400, 300) {
		t.Fatal("Esc hint missing")
	}
	white, minR, maxR := 0, 999, -1
	for y := int(chip.Y) + 8; y < int(chip.Y+chip.H)-8; y++ {
		for x := int(chip.X) + 5; x < int(chip.X)+9; x++ {
			if x < 0 || y < 0 || x >= 400 || y >= 300 {
				continue
			}
			p := tt.Image().RGBAAt(x, y)
			minR = min(minR, int(p.R))
			maxR = max(maxR, int(p.R))
		}
	}
	for y := int(chip.Y); y < int(chip.Y+chip.H); y++ {
		for x := int(chip.X); x < int(chip.X+chip.W); x++ {
			if x < 0 || y < 0 || x >= 400 || y >= 300 {
				continue
			}
			p := tt.Image().RGBAAt(x, y)
			if p.R > 240 && p.G > 240 && p.B > 240 {
				white++
			}
		}
	}
	if white < 10 {
		t.Fatal("hint text is not white")
	}
	if maxR-minR > 6 {
		t.Fatalf("hint chip background is not a flat colour: %d..%d", minR, maxR)
	}
}

func TestSmoothStrokeKeepsStraightLinesStraight(t *testing.T) {
	points := [][2]float32{{100, 100}, {200, 100}, {300, 100}, {400, 100}}
	b := smoothStroke(points).Bounds()
	if b.Y < 99.5 || b.Y+b.H > 100.5 || b.H > 1 {
		t.Fatalf("straight drag must stay straight: %+v", b)
	}
	if b.X > 100.5 || b.X+b.W < 399.5 {
		t.Fatalf("stroke must span the drag: %+v", b)
	}
	// A right angle is rounded instead of showing a hard corner.
	corner := smoothStroke([][2]float32{{100, 100}, {300, 100}, {300, 220}})
	cb := corner.Bounds()
	if cb.X+cb.W > 300.5 || cb.Y+cb.H > 220.5 {
		t.Fatalf("smoothed corner overshoots: %+v", cb)
	}
}

func TestRegionMarkToolDrawsMultipleDashedBoxes(t *testing.T) {
	s := testSelection()
	s.tool = toolMark
	tt := ui.NewTester(s.view, 400, 300)
	tt.Press(100, 90)
	tt.Move(180, 140)
	tt.Release(180, 140)
	tt.Press(200, 150)
	tt.Move(320, 210)
	tt.Release(320, 210)
	if len(s.annotations) != 2 || s.annotations[0].kind != annotationMark {
		t.Fatalf("region marks missing: %+v", s.annotations)
	}
	if r := s.annotations[0].rect; r.W != 80 || r.H != 50 {
		t.Fatalf("first mark geometry: %+v", r)
	}
	img := tt.Image()
	dark := 0
	for x := 100; x <= 180; x++ {
		for y := 88; y <= 94; y++ {
			if p := img.RGBAAt(x, y); p.R > 180 && p.G < 110 {
				dark++
			}
		}
	}
	if dark == 0 {
		t.Fatal("region mark is not drawn in red")
	}
}

func TestRegionMarkDraftShowsWhileDragging(t *testing.T) {
	s := testSelection()
	s.tool = toolMark
	tt := ui.NewTester(s.view, 400, 300)
	tt.Press(100, 90)
	tt.Move(220, 160)
	if len(s.annotations) != 0 {
		t.Fatal("mark must not commit before release")
	}
	red := 0
	img := tt.Image()
	for x := 100; x <= 220; x++ {
		for y := 86; y <= 96; y++ {
			if p := img.RGBAAt(x, y); p.R > 180 && p.G < 110 {
				red++
			}
		}
	}
	if red == 0 {
		t.Fatal("draft mark is not visible while dragging")
	}
	tt.Release(220, 160)
	if len(s.annotations) != 1 {
		t.Fatalf("mark not committed: %+v", s.annotations)
	}
}

func TestRegionMarkDraftShowsOnFirstDrag(t *testing.T) {
	s := testSelection()
	if len(s.annotations) != 0 {
		t.Fatal("test setup must start empty")
	}
	s.tool = toolMark
	tt := ui.NewTester(s.view, 400, 300)
	tt.Press(120, 100)
	tt.Move(260, 170)
	img := tt.Image()
	hits := 0
	for x := 120; x <= 260; x++ {
		for y := 96; y <= 108; y++ {
			p := img.RGBAAt(x, y)
			if p.R > 180 && p.G < 110 && p.B < 110 {
				hits++
			}
		}
	}
	if hits == 0 {
		t.Fatal("first drag shows no dashed outline")
	}
	if len(s.annotations) != 0 {
		t.Fatal("mark must not commit before release")
	}
	tt.Release(260, 170)
	if len(s.annotations) != 1 {
		t.Fatal("mark was not committed")
	}
}

func hasWhitePixels(tt *ui.Tester, w, h int) bool {
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := tt.Image().RGBAAt(x, y)
			if p.R > 240 && p.G > 240 && p.B > 240 {
				return true
			}
		}
	}
	return false
}

// The region marker is a fine dashed line: about three pixels thick, with a
// dash and a gap every markDash+markGap pixels along the edge.
func TestMarkOutlineIsThinAndDenselyDashed(t *testing.T) {
	box := ui.Rect{X: 20, Y: 20, W: 260, H: 140}
	im := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(255, 255, 255)).Draw(func(p *ui.Painter, r ui.Rect) {
			drawDashedRoundedRect(p, box, markCornerRadius, markWidth, markDash, markGap, penColor)
		})
	}, 300, 180).Image()
	red := func(x, y int) bool { c := im.RGBAAt(x, y); return c.R > 180 && c.G < 120 }
	// Along the top edge, between the corners, count the dashes.
	y := int(box.Y + markWidth/2)
	dashes, inside := 0, false
	for x := int(box.X + markCornerRadius); x < int(box.X+box.W-markCornerRadius); x++ {
		if r := red(x, y); r && !inside {
			dashes++
			inside = true
		} else if !r {
			inside = false
		}
	}
	span := box.W - 2*markCornerRadius
	if want := int(span / (markDash + markGap)); dashes < want-1 || dashes > want+2 {
		t.Fatalf("top edge has %d dashes, want about %d", dashes, want)
	}
	// Through a dash, the line is as thick as markWidth.
	for x := int(box.X + markCornerRadius); x < int(box.X+box.W); x++ {
		if red(x, y) && red(x+2, y) {
			thick := 0
			for yy := int(box.Y) - 2; yy < int(box.Y)+10; yy++ {
				if red(x+1, yy) {
					thick++
				}
			}
			if thick < 2 || thick > 4 {
				t.Fatalf("line is %d px thick, want about %.0f", thick, markWidth)
			}
			return
		}
	}
	t.Fatal("no dash found on the top edge")
}

func TestTextAnnotationInputAndRendering(t *testing.T) {
	s := testSelection()
	s.tool = toolText
	tt := ui.NewTester(s.view, 400, 300)
	tt.ClickAt(100, 100)
	if !s.textEditing {
		t.Fatal("click should open text input")
	}
	tt.Type("你好 Text")
	tt.Key(0, ui.KeyEnter)
	if s.textEditing || len(s.annotations) != 1 || s.annotations[0].text != "你好 Text" {
		t.Fatalf("text not committed: %+v %q", s.annotations, s.textDraft)
	}
	s.capturing = true
	im := ui.NewTester(s.view, 400, 300).Image()
	red, black := 0, 0
	for y := 100; y < 135; y++ {
		for x := 98; x < 210; x++ {
			p := im.RGBAAt(x, y)
			if p.R > 150 && p.G < 100 && p.B < 100 {
				red++
			}
			if p.R < 12 && p.G < 12 && p.B < 12 {
				black++
			}
		}
	}
	if red == 0 || black == 0 {
		t.Fatalf("missing red glyphs or black outline: red=%d black=%d", red, black)
	}
}

func TestTextDraftCommitsOnToolChange(t *testing.T) {
	s := testSelection()
	s.tool = toolText
	s.handleAnnotationInput(100, 100, true, true)
	s.textDraft = "标注"
	s.setTool(toolPen)
	if s.textEditing || len(s.annotations) != 1 || s.annotations[0].text != "标注" {
		t.Fatalf("draft lost on tool change: %+v", s.annotations)
	}
}

func TestTextPreviewAndDrag(t *testing.T) {
	s := testSelection()
	s.tool = toolText
	tt := ui.NewTester(s.view, 400, 300)
	tt.ClickAt(100, 100)
	tt.Type("测试")
	preview := tt.Image()
	red, black := 0, 0
	for y := 100; y < 135; y++ {
		for x := 100; x < 155; x++ {
			p := preview.RGBAAt(x, y)
			if p.R > 150 && p.G < 100 && p.B < 100 {
				red++
			}
			if p.R < 12 && p.G < 12 && p.B < 12 {
				black++
			}
		}
	}
	if red == 0 || black == 0 {
		t.Fatalf("preview missing styled text: red=%d black=%d", red, black)
	}
	tt.Key(0, ui.KeyEnter)
	if len(s.annotations) != 1 {
		t.Fatal("text not committed")
	}
	tt.Press(110, 110)
	tt.Move(160, 140)
	tt.Release(160, 140)
	if s.annotations[0].rect.X != 150 || s.annotations[0].rect.Y != 130 || s.textEditing {
		t.Fatalf("text did not move: %+v editing=%v", s.annotations[0].rect, s.textEditing)
	}
}

func TestMoreOptionsSetStyleQualityAndPath(t *testing.T) {
	s := wideSelection()
	tt := ui.NewTester(s.view, 1400, 800)
	if err := tt.Click("更多选项"); err != nil {
		t.Fatal(err)
	}
	if !s.moreOpen || !tt.HasText("浅色卡片") {
		t.Fatalf("the more popover must open: %q", tt.Texts())
	}
	if err := tt.Click("浅色卡片"); err != nil {
		t.Fatal(err)
	}
	if s.style != styleLightCard {
		t.Fatalf("style = %v", s.style)
	}
	if err := tt.Click("高"); err != nil {
		t.Fatal(err)
	}
	if s.quality != qualityHigh {
		t.Fatalf("quality = %v", s.quality)
	}
	tt.Key(0, ui.KeyEscape)
	if s.moreOpen || !s.selected {
		t.Fatal("Escape must close the popover first and keep the region")
	}
}

func TestBlurAppliesOnReleaseInsideOnly(t *testing.T) {
	s := testSelection()
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			v := uint8(0)
			if (x/4+y/4)%2 == 0 {
				v = 255
			}
			s.snapshot.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	s.bitmap = ui.NewBitmap(s.snapshot)
	s.tool = toolBlur
	s.handleAnnotationInput(120, 90, true, true)
	s.handleAnnotationInput(260, 190, true, false)
	s.handleAnnotationInput(260, 190, false, false)
	if len(s.annotations) != 1 || s.annotations[0].outside {
		t.Fatalf("blur must apply at once, inside the box: %+v", s.annotations)
	}
	s.capturing = true
	im := ui.NewTester(s.view, 400, 300).Image()
	inside, outside := im.RGBAAt(190, 140), im.RGBAAt(80, 70)
	if inside.R < 80 || inside.R > 175 || (outside.R != 0 && outside.R != 255) {
		t.Fatalf("inside/outside: %v / %v", inside, outside)
	}
}

func TestSetAnnotationColorPicksOutline(t *testing.T) {
	s := testSelection()
	s.setAnnotationColor(ui.RGB(253, 216, 53))
	if s.secondaryColor != ui.RGB(0, 0, 0) {
		t.Fatal("light colors take a black outline")
	}
	s.setAnnotationColor(ui.RGB(33, 33, 33))
	if s.secondaryColor != ui.RGB(255, 255, 255) {
		t.Fatal("near-black takes a white outline")
	}
}

func TestSpotlightFeathersOutsideAndKeepsInsideClear(t *testing.T) {
	s := testSelection()
	s.tool = toolSpotlight
	s.handleAnnotationInput(120, 100, true, true)
	s.handleAnnotationInput(240, 180, true, false)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, ui.RGB(200, 200, 200), 0)
			s.paintAnnotations(p)
		})
	}, 400, 300)
	check := func() {
		t.Helper()
		img := tt.Image()
		if center, outside, clipped := img.RGBAAt(180, 140).R, img.RGBAAt(80, 140).R, img.RGBAAt(20, 140).R; center != 200 || outside < 154 || outside > 158 || clipped != 200 {
			t.Fatalf("spotlight center=%d outside=%d beyond selection=%d", center, outside, clipped)
		}
		for _, side := range [][3]image.Point{
			{{110, 140}, {119, 140}, {130, 140}},
			{{249, 140}, {240, 140}, {229, 140}},
			{{180, 90}, {180, 99}, {180, 110}},
			{{180, 189}, {180, 180}, {180, 169}},
		} {
			outer := img.RGBAAt(side[0].X, side[0].Y).R
			edge := img.RGBAAt(side[1].X, side[1].Y).R
			inner := img.RGBAAt(side[2].X, side[2].Y).R
			if outer < 157 || edge <= outer || inner <= edge || inner >= 200 {
				t.Errorf("feather across the drawn edge %v: outer=%d edge=%d inner=%d", side, outer, edge, inner)
			}
		}
		for _, point := range []image.Point{{120, 100}, {239, 100}, {120, 179}, {239, 179}} {
			if value := img.RGBAAt(point.X, point.Y).R; value < 161 || value > 165 {
				t.Errorf("corner %v: expected a soft radial falloff, got %d", point, value)
			}
		}
	}
	check()
	s.handleAnnotationInput(240, 180, false, false)
	tt.Advance(0)
	check()
	s.undoAnnotation()
	if s.hasAnnotations() {
		t.Fatal("undo should remove the spotlight")
	}
	s.redoAnnotation()
	s.handleAnnotationInput(70, 60, true, true)
	s.handleAnnotationInput(100, 90, false, false)
	if len(s.annotations) != 1 || s.annotations[0].rect.X != 70 {
		t.Fatalf("redrawing should move the spotlight: %+v", s.annotations)
	}
	s.undoAnnotation()
	if len(s.annotations) != 1 || s.annotations[0].rect.X != 120 {
		t.Fatalf("undo should restore the previous spotlight: %+v", s.annotations)
	}
}

func TestSpotlightToolbarAndAutomaticFeather(t *testing.T) {
	s := wideSelection()
	tt := ui.NewTester(s.view, 1400, 800)
	if err := tt.Click("聚光"); err != nil {
		t.Fatal(err)
	}
	if s.tool != toolSpotlight || tt.HasText("渐变宽度") {
		t.Fatalf("unexpected spotlight toolbar: tool=%v texts=%v", s.tool, tt.Texts())
	}
	tt.Press(500, 200)
	tt.Move(610, 270)
	tt.Release(610, 270)
	if len(s.annotations) != 1 || spotlightFeatherPixels(s.annotations[0].rect, s.scale) != 39 {
		t.Fatalf("expected a spotlight with a 39 px feather: %+v", s.annotations)
	}

	for _, tc := range []struct {
		box   ui.Rect
		scale float64
		want  int
	}{
		{ui.Rect{W: 10, H: 150}, 1, 6},
		{ui.Rect{W: 500, H: 150}, 1, 83},
		{ui.Rect{W: 75, H: 150}, 2, 83},
		{ui.Rect{W: 800, H: 600}, 1, 120},
	} {
		if got := spotlightFeatherPixels(tc.box, tc.scale); got != tc.want {
			t.Errorf("box %v at scale %g: got %d px, want %d", tc.box, tc.scale, got, tc.want)
		}
	}
}

func TestBlackoutFillsSolidBlackWith335Shadow(t *testing.T) {
	dx, dy := blackoutShadowDelta()
	// 335° at 3 px offset: +2.72 right, +1.27 down.
	if dx < 2.6 || dx > 2.8 || dy < 1.1 || dy > 1.4 {
		t.Fatalf("shadow delta at 335°: (%v, %v)", dx, dy)
	}
	s := wideSelection()
	tt := ui.NewTester(s.view, 1400, 800)
	if err := tt.Click("涂黑"); err != nil {
		t.Fatal(err)
	}
	if s.tool != toolBlackout {
		t.Fatalf("tool = %v, want toolBlackout", s.tool)
	}
	tt.Press(500, 200)
	tt.Move(660, 280)
	tt.Release(660, 280)
	if len(s.annotations) != 1 || s.annotations[0].kind != annotationBlackout {
		t.Fatalf("blackout not committed: %+v", s.annotations)
	}
	img := tt.Image()
	// Inside the box: solid pure black.
	inside := img.RGBAAt(580, 240)
	if inside.R != 0 || inside.G != 0 || inside.B != 0 {
		t.Fatalf("inside must be solid black, got %+v", inside)
	}
	// 1 px right of the box (within the 2.72 px shadow): 85% black over white (~38).
	shadow := img.RGBAAt(661, 240)
	if shadow.R < 32 || shadow.R > 44 || shadow.G != shadow.R || shadow.B != shadow.R {
		t.Fatalf("right shadow must be ~85%% black over white (~38), got %+v", shadow)
	}
	// Left and above the box: untouched white.
	if left := img.RGBAAt(498, 240); left.R < 250 {
		t.Fatalf("left side must have no shadow, got %+v", left)
	}
	if above := img.RGBAAt(580, 198); above.R < 250 {
		t.Fatalf("top side must have no shadow, got %+v", above)
	}
	s.undoAnnotation()
	if len(s.annotations) != 0 {
		t.Fatal("undo must remove the blackout")
	}
	s.redoAnnotation()
	if len(s.annotations) != 1 {
		t.Fatal("redo must restore the blackout")
	}
}

func TestBlurAndBlackoutHoverTooltips(t *testing.T) {
	s := wideSelection()
	tt := ui.NewTester(s.view, 1400, 800)
	for _, tc := range []struct {
		label, want string
	}{
		{"模糊", "仅适合弱化画面"},
		{"涂黑", "彻底覆盖原像素"},
	} {
		r, ok := tt.Find(tc.label)
		if !ok {
			t.Fatalf("%q button missing", tc.label)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(700 * time.Millisecond)
		if !tt.HasText(tc.want) {
			t.Fatalf("hovering %q did not show %q: %q", tc.label, tc.want, tt.Texts())
		}
	}
}
