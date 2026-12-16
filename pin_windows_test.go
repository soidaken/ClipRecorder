package main

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPinnedShotDragsOnPressAndClosesOnDoubleClick(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 120))
	closed := 0
	p := &pinnedShot{img: img, bitmap: ui.NewBitmap(img), zoom: 1, onClose: func() { closed++ }}
	a := &app{}
	tt := ui.NewTester(func(c *ui.Context) { a.pinView(c, p) }, 200, 120)

	// Single press must fall through to DragWindow without closing.
	tt.Press(80, 60)
	tt.Release(80, 60)
	if closed != 0 {
		t.Fatalf("single click closed the pinned shot")
	}

	// Second press in quick succession is a double-click and closes it.
	tt.Press(80, 60)
	tt.Release(80, 60)
	if closed != 1 {
		t.Fatalf("double click close count = %d, want 1", closed)
	}
}
