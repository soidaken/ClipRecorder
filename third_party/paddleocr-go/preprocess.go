package ocr

import (
	"fmt"
	"image"
	"math"

	"golang.org/x/image/draw"
)

// DetPreprocessOptions configures detection-model preprocessing. Defaults
// match PaddleOCR's DetResizeForTest + NormalizeImage operators; the exact
// values must still be verified against whichever PP-OCRv5 ONNX export is
// pinned (see go-ocr's open follow-ups) before shipping - these are the
// well-documented PaddleOCR defaults, not yet confirmed against that specific
// artifact's own config.
type DetPreprocessOptions struct {
	LimitSideLen int
	// Mean/Std are per-channel in BGR order (index 0=B, 1=G, 2=R) - PaddleOCR
	// decodes images via OpenCV (cv2.imread, BGR by default) and normalizes
	// in that same channel order without ever converting to RGB, so the
	// model's input tensor channel 0 is normalized Blue, not Red. Confirmed
	// against the official PP-OCRv5_mobile_det inference.yml
	// (DecodeImage.img_mode: BGR). Getting this backwards silently swaps R
	// and B for every pixel - not a shape/crash bug, so nothing catches it
	// except comparing against a real model's actual behavior.
	Mean [3]float32
	Std  [3]float32
}

// DefaultDetPreprocessOptions returns PaddleOCR's documented defaults
// (ImageNet mean/std, 960px side limit).
func DefaultDetPreprocessOptions() DetPreprocessOptions {
	return DetPreprocessOptions{
		LimitSideLen: 960,
		Mean:         [3]float32{0.485, 0.456, 0.406},
		Std:          [3]float32{0.229, 0.224, 0.225},
	}
}

// PreprocessDetection resizes img per PaddleOCR's DetResizeForTest
// (resize_image_type0): each side independently rounded to the nearest
// multiple of 32 (minimum 32), after first scaling down so the longer side
// does not exceed LimitSideLen. Returns NCHW float32 data (batch size 1,
// normalized per-channel) plus the height/width resize ratios needed to map
// detected boxes back to img's original pixel coordinates.
func PreprocessDetection(img image.Image, opts DetPreprocessOptions) (data []float32, shape []int64, ratioH, ratioW float64, err error) {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, nil, 0, 0, fmt.Errorf("ocr: empty image")
	}

	maxSide := srcW
	if srcH > maxSide {
		maxSide = srcH
	}
	scale := 1.0
	if maxSide > opts.LimitSideLen {
		scale = float64(opts.LimitSideLen) / float64(maxSide)
	}

	resizeH := roundToMultiple32(int(float64(srcH)*scale), 32)
	resizeW := roundToMultiple32(int(float64(srcW)*scale), 32)

	dst := image.NewRGBA(image.Rect(0, 0, resizeW, resizeH))
	draw.BiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)

	data = make([]float32, 3*resizeH*resizeW)
	planeSize := resizeH * resizeW
	for y := 0; y < resizeH; y++ {
		for x := 0; x < resizeW; x++ {
			r, g, bch, _ := dst.At(x, y).RGBA() // 16-bit-scaled channel values
			idx := y*resizeW + x
			// Channel order is BGR, not RGB - see DetPreprocessOptions.Mean's doc.
			data[0*planeSize+idx] = (float32(bch>>8)/255 - opts.Mean[0]) / opts.Std[0]
			data[1*planeSize+idx] = (float32(g>>8)/255 - opts.Mean[1]) / opts.Std[1]
			data[2*planeSize+idx] = (float32(r>>8)/255 - opts.Mean[2]) / opts.Std[2]
		}
	}

	ratioH = float64(resizeH) / float64(srcH)
	ratioW = float64(resizeW) / float64(srcW)
	return data, []int64{1, 3, int64(resizeH), int64(resizeW)}, ratioH, ratioW, nil
}

func roundToMultiple32(v, mult int) int {
	r := ((v + mult/2) / mult) * mult
	if r < mult {
		r = mult
	}
	return r
}

// RecPreprocessOptions configures recognition-model preprocessing. Defaults
// match PP-OCRv4/v5's documented rec image shape (3, 48, 320) and (px/255 -
// 0.5)/0.5 normalization - a single mean/std applied uniformly across
// channels, distinct from detection's per-channel ImageNet stats. Must be
// verified against the actual pinned model, same caveat as det options.
type RecPreprocessOptions struct {
	TargetHeight int
	TargetWidth  int // minimum width; narrower resized images are right-zero-padded
}

// DefaultRecPreprocessOptions returns PP-OCRv4/v5's documented defaults.
func DefaultRecPreprocessOptions() RecPreprocessOptions {
	return RecPreprocessOptions{TargetHeight: 48, TargetWidth: 320}
}

// PreprocessRecognition resizes a cropped text-line image to TargetHeight,
// preserving aspect ratio and right-zero-padding to at least TargetWidth
// (matches PaddleOCR's dynamic-width resize_norm_img).
// Returns NCHW float32 data for batch size 1, channel order BGR (see
// DetPreprocessOptions.Mean's doc - the same PaddleOCR BGR-decode convention
// applies here even though the 0.5/0.5 normalization constant is identical
// across channels, since channel *order* still matters to the model).
func PreprocessRecognition(img image.Image, opts RecPreprocessOptions) (data []float32, shape []int64, err error) {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, nil, fmt.Errorf("ocr: empty image")
	}

	ratio := float64(srcW) / float64(srcH)
	resizedW := int(math.Ceil(float64(opts.TargetHeight) * ratio))
	if resizedW < 1 {
		resizedW = 1
	}
	width := max(opts.TargetWidth, resizedW)

	dst := image.NewRGBA(image.Rect(0, 0, resizedW, opts.TargetHeight))
	draw.BiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)

	data = make([]float32, 3*opts.TargetHeight*width) // zero-initialized == zero padding
	planeSize := opts.TargetHeight * width
	for y := 0; y < opts.TargetHeight; y++ {
		for x := 0; x < resizedW; x++ {
			r, g, bch, _ := dst.At(x, y).RGBA()
			idx := y*width + x
			// Channel order is BGR, not RGB - see PreprocessRecognition's doc.
			data[0*planeSize+idx] = (float32(bch>>8)/255 - 0.5) / 0.5
			data[1*planeSize+idx] = (float32(g>>8)/255 - 0.5) / 0.5
			data[2*planeSize+idx] = (float32(r>>8)/255 - 0.5) / 0.5
		}
	}

	return data, []int64{1, 3, int64(opts.TargetHeight), int64(width)}, nil
}
