// Package localocr runs PP-OCRv4 locally for screenshot text recognition.
package localocr

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	ocr "github.com/getcharzp/go-ocr"
	"github.com/getcharzp/go-ocr/paddle"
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
	results, err := state.engine.RunOCR(img)
	if err != nil {
		return "", err
	}
	return joinResults(results), nil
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
	for _, name := range []string{"det.onnx", "rec.onnx", "dict.txt", "onnxruntime.dll"} {
		data, readErr := assets.ReadFile("assets/" + name)
		if readErr != nil {
			return nil, readErr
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
	return paddle.NewEngine(paddle.Config{OnnxRuntimeLibPath: filepath.Join(dir, "onnxruntime.dll"), DetModelPath: filepath.Join(dir, "det.onnx"), RecModelPath: filepath.Join(dir, "rec.onnx"), DictPath: filepath.Join(dir, "dict.txt"), RecModelNumClasses: 6625, NumThreads: 4})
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
