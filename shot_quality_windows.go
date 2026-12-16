package main

import (
	"cliprecorder/internal/i18n"
	"image"

	"golang.org/x/image/draw"
)

// shotQuality is how much of the selection is copied. The clipboard only
// carries lossless PNG (mygo writes the registered PNG format), so the levels
// differ in resolution: medium and high keep every physical pixel.
type shotQuality int

const (
	qualityLow shotQuality = iota
	qualityMedium
	qualityHigh
)

// lowQualityLongestSide is the longest side a low quality copy keeps.
const lowQualityLongestSide = 1280

func (q shotQuality) label() string {
	switch q {
	case qualityLow:
		return i18n.T("低")
	case qualityHigh:
		return i18n.T("高")
	default:
		return i18n.T("中")
	}
}

// resizeCopy returns img as it should be copied at this quality level.
func (q shotQuality) resizeCopy(img image.Image) image.Image {
	if q != qualityLow {
		return img
	}
	b := img.Bounds()
	longest := max(b.Dx(), b.Dy())
	if longest <= lowQualityLongestSide {
		return img
	}
	scale := float64(lowQualityLongestSide) / float64(longest)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}
