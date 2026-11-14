package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestColorHex(t *testing.T) {
	if got := colorHex(color.RGBA{R: 1, G: 171, B: 255, A: 255}); got != "#01ABFF" {
		t.Fatalf("hex: %s", got)
	}
}
func TestPickerPlacementAvoidsPointerAndStaysOnDesktop(t *testing.T) {
	desktop := image.Rect(-1000, -200, 1200, 800)
	for _, point := range []image.Point{{0, 0}, {1199, 799}, {-999, -199}} {
		r := pickerPlacement(point, desktop, 230, 90, 22)
		if !r.In(desktop) || point.In(r) {
			t.Fatalf("invalid placement for %v: %v", point, r)
		}
	}
}
func TestOCRSelectionWaitsForDrag(t *testing.T) {
	s := testSelection()
	s.selected = false
	s.ocr = true
	tt := ui.NewTester(s.view, 400, 300)
	if !tt.HasText("拖动框选文字区域，松开后识别并复制 · Esc / 右键取消") {
		t.Fatal("OCR selection hint missing")
	}
	tt.Press(70, 60)
	tt.Move(200, 160)
	tt.Release(200, 160)
	if !s.selected || s.physicalRect() != image.Rect(70, 60, 200, 160) {
		t.Fatalf("OCR selection: %+v", s.rect)
	}
}
