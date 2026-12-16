package localocr

import (
	ocr "github.com/getcharzp/go-ocr"
	"image"
	"image/png"
	"os"
	"testing"
)

func TestRecognizeSmallScreenshotLabel(t *testing.T) {
	f, err := os.Open("testdata/small-label.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Recognize(img)
	if err != nil {
		t.Fatal(err)
	}
	if got != "SHA256证书指纹" {
		t.Fatalf("recognized %q", got)
	}
}

func TestWideTilesCoverSelectionWithoutDuplicateOwnership(t *testing.T) {
	bounds := image.Rect(100, 30, 4100, 100)
	tiles := wideTiles(bounds)
	if len(tiles) < 2 {
		t.Fatal("wide image must be split")
	}
	for x := bounds.Min.X; x < bounds.Max.X; x++ {
		count := 0
		for _, tile := range tiles {
			if x >= tile.keepMin && x < tile.keepMax {
				count++
				if x < tile.bounds.Min.X || x >= tile.bounds.Max.X {
					t.Fatal("ownership lies outside tile")
				}
			}
		}
		if count != 1 {
			t.Fatalf("x=%d owned by %d tiles", x, count)
		}
	}
}

func TestJoinResultsReadingOrder(t *testing.T) {
	got := joinResults([]ocr.RecResult{{Box: [4]int{150, 10, 220, 30}, Text: "world"}, {Box: [4]int{10, 9, 100, 30}, Text: "Hello"}, {Box: [4]int{10, 50, 120, 70}, Text: "第二行"}})
	if got != "Hello world\n第二行" {
		t.Fatalf("reading order: %q", got)
	}
}
