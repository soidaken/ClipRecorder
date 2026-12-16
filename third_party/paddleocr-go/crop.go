package ocr

import (
	"fmt"
	"image"
	"image/color"
	"math"
)

// cropWarp extracts and perspective-corrects the text region defined by box
// out of img, mirroring PaddleOCR's get_rotate_crop_image: the crop's target
// size is the box's own max(top,bottom) width and max(left,right) height,
// sampled via an inverse homography (dest rectangle -> source quad) with
// bilinear interpolation and edge-clamped (border-replicate) sampling. If the
// resulting crop is much taller than wide (height/width >= 1.5, PaddleOCR's
// threshold for likely-vertical text), it is rotated 90 degrees
// counter-clockwise (matching numpy's rot90 default, which PaddleOCR relies
// on) before being handed to the recognition model.
func cropWarp(img image.Image, box Box) (image.Image, error) {
	c := box.Corners
	src := [4]point{
		{float64(c[0].X), float64(c[0].Y)},
		{float64(c[1].X), float64(c[1].Y)},
		{float64(c[2].X), float64(c[2].Y)},
		{float64(c[3].X), float64(c[3].Y)},
	}

	width := int(math.Max(dist(src[0], src[1]), dist(src[2], src[3])))
	height := int(math.Max(dist(src[0], src[3]), dist(src[1], src[2])))
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}

	dst := [4]point{{0, 0}, {float64(width), 0}, {float64(width), float64(height)}, {0, float64(height)}}

	// Solve dest->src directly (arguments swapped from the "natural" src->dst
	// direction) so applying the result to output pixel coords gives the
	// source coords to sample - see solveHomography's doc comment.
	a, b, cc, d, e, f, g, h, err := solveHomography(dst, src)
	if err != nil {
		return nil, fmt.Errorf("ocr: crop warp: %w", err)
	}

	crop := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			sx, sy := applyHomography(a, b, cc, d, e, f, g, h, float64(x)+0.5, float64(y)+0.5)
			crop.Set(x, y, bilinearSample(img, sx, sy))
		}
	}

	if float64(height)/float64(width) >= 1.5 {
		return rotate90CCW(crop), nil
	}
	return crop, nil
}

func dist(a, b point) float64 {
	return hypot(b.X-a.X, b.Y-a.Y)
}

// bilinearSample samples img at fractional coordinates (x, y), clamping to
// the image bounds (border-replicate) rather than wrapping or returning
// transparent/black outside the source box - matches PaddleOCR's
// cv2.BORDER_REPLICATE.
func bilinearSample(img image.Image, x, y float64) color.RGBA {
	b := img.Bounds()
	minX, maxX := float64(b.Min.X), float64(b.Max.X-1)
	minY, maxY := float64(b.Min.Y), float64(b.Max.Y-1)
	x = clampFloat(x, minX, maxX)
	y = clampFloat(y, minY, maxY)

	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	x1, y1 := x0+1, y0+1
	if x1 > int(maxX) {
		x1 = int(maxX)
	}
	if y1 > int(maxY) {
		y1 = int(maxY)
	}
	fx := x - float64(x0)
	fy := y - float64(y0)

	r00, g00, b00, a00 := rgba64(img.At(x0, y0))
	r10, g10, b10, a10 := rgba64(img.At(x1, y0))
	r01, g01, b01, a01 := rgba64(img.At(x0, y1))
	r11, g11, b11, a11 := rgba64(img.At(x1, y1))

	lerp := func(v00, v10, v01, v11 float64) float64 {
		top := v00 + (v10-v00)*fx
		bot := v01 + (v11-v01)*fx
		return top + (bot-top)*fy
	}

	return color.RGBA{
		R: uint8(clampFloat(lerp(r00, r10, r01, r11), 0, 255)),
		G: uint8(clampFloat(lerp(g00, g10, g01, g11), 0, 255)),
		B: uint8(clampFloat(lerp(b00, b10, b01, b11), 0, 255)),
		A: uint8(clampFloat(lerp(a00, a10, a01, a11), 0, 255)),
	}
}

func rgba64(c color.Color) (r, g, b, a float64) {
	rr, gg, bb, aa := c.RGBA() // 16-bit-scaled
	return float64(rr >> 8), float64(gg >> 8), float64(bb >> 8), float64(aa >> 8)
}

// rotate90CCW rotates src 90 degrees counter-clockwise, matching numpy's
// rot90(m, k=1) default (the convention PaddleOCR's rotate-crop step uses):
// a source pixel at (x, y) in a W x H image lands at (y, W-1-x) in the
// resulting H x W image.
func rotate90CCW(src *image.RGBA) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}
