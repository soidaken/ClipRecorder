// Package localocr runs PP-OCRv4 locally for screenshot text recognition.
package localocr

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	paddle "github.com/Allod-Solutions/go-ocr"
	ocr "github.com/getcharzp/go-ocr"
)

//go:embed assets/det.onnx assets/rec.onnx assets/dict.txt assets/onnxruntime.dll
var assets embed.FS

var state struct {
	sync.Mutex
	engine *paddle.Engine
}

// Recognize reuses one CPU engine; the mutex also avoids concurrent model runs.
func Recognize(img image.Image) (string, error) {
	state.Lock()
	defer state.Unlock()
	if state.engine == nil {
		engine, err := newEngine()
		if err != nil {
			return "", err
		}
		state.engine = engine
	}
	var results []ocr.RecResult
	for _, tile := range wideTiles(img.Bounds()) {
		part := image.NewRGBA(image.Rect(0, 0, tile.bounds.Dx(), tile.bounds.Dy()))
		draw.Draw(part, part.Bounds(), img, tile.bounds.Min, draw.Src)
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, part); err != nil {
			return "", err
		}
		found, err := state.engine.RecognizeLines(context.Background(), encoded.Bytes())
		if err != nil {
			return "", err
		}
		for _, line := range found {
			corners := line.Box.Corners
			x0, y0, x1, y1 := int(corners[0].X), int(corners[0].Y), int(corners[0].X), int(corners[0].Y)
			for _, point := range corners[1:] {
				x0 = min(x0, int(point.X))
				y0 = min(y0, int(point.Y))
				x1 = max(x1, int(point.X))
				y1 = max(y1, int(point.Y))
			}
			result := ocr.RecResult{Text: line.Text, Box: [4]int{x0, y0, x1, y1}}
			mid := tile.bounds.Min.X + (result.Box[0]+result.Box[2])/2
			if mid < tile.keepMin || mid >= tile.keepMax {
				continue
			}
			result.Box[0] += tile.bounds.Min.X
			result.Box[2] += tile.bounds.Min.X
			result.Box[1] += tile.bounds.Min.Y
			result.Box[3] += tile.bounds.Min.Y
			results = append(results, result)
		}
	}
	return joinResults(results), nil
}

type ocrTile struct {
	bounds           image.Rectangle
	keepMin, keepMax int
}

// Overlap adjacent tiles so text crossing a boundary remains visible; assign
// results by their midpoint so the shared area does not duplicate text.
func wideTiles(bounds image.Rectangle) []ocrTile {
	const width, overlap = 1280, 256
	if bounds.Dx() <= width {
		return []ocrTile{{bounds, bounds.Min.X, bounds.Max.X}}
	}
	var tiles []ocrTile
	for x := bounds.Min.X; x < bounds.Max.X; x += width - overlap {
		end := min(x+width, bounds.Max.X)
		left, right := x, end
		if x > bounds.Min.X {
			left += overlap / 2
		}
		if end < bounds.Max.X {
			right -= overlap / 2
		}
		tiles = append(tiles, ocrTile{image.Rect(x, bounds.Min.Y, end, bounds.Max.Y), left, right})
		if end == bounds.Max.X {
			break
		}
	}
	return tiles
}

func newEngine() (*paddle.Engine, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, "ClipRecorder", "ocr", "ppocrv4-1")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	for _, name := range []string{"det.onnx", "rec.onnx", "charset.txt", "onnxruntime.dll"} {
		source := name
		if name == "charset.txt" {
			source = "dict.txt"
		}
		data, readErr := assets.ReadFile("assets/" + source)
		if readErr != nil {
			return nil, readErr
		}
		if name == "charset.txt" {
			data = append([]byte("blank\n"), data...)
		}
		path := filepath.Join(dir, name)
		if existing, readErr := os.ReadFile(path); readErr == nil && bytes.Equal(existing, data) {
			continue
		}
		tmp, err := os.CreateTemp(dir, "ocr-*")
		if err != nil {
			return nil, err
		}
		tmpName := tmp.Name()
		if _, err = tmp.Write(data); err == nil {
			err = tmp.Close()
		} else {
			tmp.Close()
		}
		if err == nil {
			err = os.Rename(tmpName, path)
		}
		if err != nil {
			os.Remove(tmpName)
			return nil, fmt.Errorf("准备 OCR 文件失败: %w", err)
		}
	}
	return paddle.New(paddle.Options{RuntimeLibPath: filepath.Join(dir, "onnxruntime.dll"), DetModelPath: filepath.Join(dir, "det.onnx"), RecModelPath: filepath.Join(dir, "rec.onnx"), RecCharsetPath: filepath.Join(dir, "charset.txt"), IntraOpNumThreads: 4})
}

// Lines are ordered top to bottom, with segments on the same line left to right.
func joinResults(results []ocr.RecResult) string {
	sort.SliceStable(results, func(i, j int) bool { return results[i].Box[1] < results[j].Box[1] })
	type line struct {
		y, bottom int
		parts     []ocr.RecResult
	}
	var lines []line
	for _, r := range results {
		if strings.TrimSpace(r.Text) == "" {
			continue
		}
		mid := (r.Box[1] + r.Box[3]) / 2
		if len(lines) == 0 || mid >= lines[len(lines)-1].bottom {
			lines = append(lines, line{y: r.Box[1], bottom: r.Box[3], parts: []ocr.RecResult{r}})
		} else {
			l := &lines[len(lines)-1]
			l.bottom = max(l.bottom, r.Box[3])
			l.parts = append(l.parts, r)
		}
	}
	var out []string
	for _, l := range lines {
		sort.SliceStable(l.parts, func(i, j int) bool { return l.parts[i].Box[0] < l.parts[j].Box[0] })
		var parts []string
		for _, p := range l.parts {
			parts = append(parts, strings.TrimSpace(p.Text))
		}
		out = append(out, strings.Join(parts, " "))
	}
	return strings.Join(out, "\n")
}
