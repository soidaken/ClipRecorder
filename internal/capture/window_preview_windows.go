package capture

import (
	"image"
	"runtime"
	"unsafe"

	"golang.org/x/image/draw"
	"golang.org/x/sys/windows"
)

var printWindow = user32.NewProc("PrintWindow")
var previewWindowRect = user32.NewProc("GetWindowRect")

// WindowPreview asks the application to render into an off-screen GDI buffer.
// It may block in the target process, so callers must limit concurrent work.
func WindowPreview(hwnd uintptr, pid uint32) *image.RGBA {
	var current uint32
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &current); err != nil || current != pid {
		return nil
	}
	var bounds struct{ left, top, right, bottom int32 }
	ok, _, _ := previewWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds)))
	width, height := int(bounds.right-bounds.left), int(bounds.bottom-bounds.top)
	if ok == 0 || width <= 0 || height <= 0 || int64(width)*int64(height) > 40_000_000 {
		return nil
	}

	// A screen DC must be released on the thread that acquired it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	surface, err := New(image.Rect(0, 0, width, height))
	if err != nil {
		return nil
	}
	defer surface.Close()
	const renderFullContent = 2
	if ok, _, _ := printWindow.Call(hwnd, surface.dc, renderFullContent); ok == 0 {
		return nil
	}
	flush.Call()

	src := &image.RGBA{
		Pix:    unsafe.Slice((*byte)(surface.pixels), width*height*4),
		Stride: width * 4, Rect: surface.Rect,
	}
	scale := min(1.0, 480.0/float64(max(width, height)))
	thumbnail := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))))
	draw.ApproxBiLinear.Scale(thumbnail, thumbnail.Bounds(), src, src.Bounds(), draw.Src, nil)
	nonBlack := false
	for i := 0; i < len(thumbnail.Pix); i += 4 {
		p := thumbnail.Pix[i : i+4]
		p[0], p[2], p[3] = p[2], p[0], 255
		nonBlack = nonBlack || p[0]|p[1]|p[2] != 0
	}
	if !nonBlack {
		return nil
	}
	return thumbnail
}
