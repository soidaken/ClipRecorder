package localocr

import (
	ocr "github.com/getcharzp/go-ocr"
	"testing"
)

func TestJoinResultsReadingOrder(t *testing.T) {
	got := joinResults([]ocr.RecResult{{Box: [4]int{150, 10, 220, 30}, Text: "world"}, {Box: [4]int{10, 9, 100, 30}, Text: "Hello"}, {Box: [4]int{10, 50, 120, 70}, Text: "第二行"}})
	if got != "Hello world\n第二行" {
		t.Fatalf("reading order: %q", got)
	}
}
