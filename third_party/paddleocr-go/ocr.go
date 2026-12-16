// Package ocr provides cgo-free OCR by running PaddleOCR's PP-OCRv5
// detection + recognition ONNX models through a real ONNX Runtime shared
// library, loaded via purego (no cgo, no C compiler). See the package
// README for usage and NOTICE for attribution of the ported detection-
// postprocessing algorithm and the ONNX Runtime API this binds to.
package ocr

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"

	_ "golang.org/x/image/bmp" // Windows clipboard images are delivered as BMP, see allodswg's clipboard_windows.go

	"github.com/Allod-Solutions/go-ocr/internal/ortapi"
)

// Options configures a new Engine. All model/library paths are plain
// filesystem paths - this package does not download or embed the ONNX
// Runtime shared library or model weights; callers own fetching those (see
// README).
type Options struct {
	RuntimeLibPath string // onnxruntime.{dll,so,dylib}
	DetModelPath   string // PP-OCRv5 detection .onnx
	RecModelPath   string // PP-OCRv5 recognition .onnx

	// RecCharsetPath is the recognition model's dictionary file, one
	// character/token per line, in class-index order. Required - there is
	// no embedded default, because a wrong or mismatched charset produces
	// silently-wrong decoded text (plausible-looking output, no error),
	// which is worse than requiring the caller to supply the file that
	// actually matches their pinned model export.
	RecCharsetPath string

	// BlankIndex is the CTC blank class index in the recognition model's
	// output, and its position within RecCharsetPath's line order. Verify
	// against the actual pinned model/dictionary; PaddleOCR has used both
	// index-0 and last-index conventions across versions. Defaults to 0.
	BlankIndex int

	IntraOpNumThreads int

	// Zero-value Det/Rec/DB options fall back to their package defaults
	// (DefaultDetPreprocessOptions / DefaultRecPreprocessOptions /
	// DefaultDBOptions) - see those functions' docs for the caveat that
	// the defaults are PaddleOCR's documented values, not yet confirmed
	// against a specific pinned model export.
	DetOptions DetPreprocessOptions
	RecOptions RecPreprocessOptions
	DBOptions  DBOptions
}

// Engine is a loaded detection+recognition pipeline. Safe for concurrent use
// by multiple goroutines - the allodswg print-DLP path runs one goroutine per
// print job and needs this guarantee.
type Engine struct {
	runtime *ortapi.Runtime

	detSession                  *ortapi.Session
	detInputName, detOutputName string
	recSession                  *ortapi.Session
	recInputName, recOutputName string

	detOpts DetPreprocessOptions
	recOpts RecPreprocessOptions
	dbOpts  DBOptions

	charset    []string
	blankIndex int
}

// New loads the ONNX Runtime library and both models, and reads the
// recognition charset. Returns an error - not a nil-and-swallowed failure -
// on any problem; "best-effort, silent on failure" is a policy decision for
// callers to make at their own call site (see allodswg's screenshot.go
// wiring), not something this reusable library bakes in.
func New(opts Options) (*Engine, error) {
	if opts.RecCharsetPath == "" {
		return nil, fmt.Errorf("ocr: RecCharsetPath is required")
	}

	rt, err := ortapi.NewRuntime(opts.RuntimeLibPath, "go-ocr")
	if err != nil {
		return nil, fmt.Errorf("ocr: %w", err)
	}

	detSess, err := rt.NewSession(opts.DetModelPath, opts.IntraOpNumThreads)
	if err != nil {
		rt.Close()
		return nil, fmt.Errorf("ocr: load detection model: %w", err)
	}
	if len(detSess.InputNames()) == 0 || len(detSess.OutputNames()) == 0 {
		detSess.Close()
		rt.Close()
		return nil, fmt.Errorf("ocr: detection model declares no inputs/outputs")
	}

	recSess, err := rt.NewSession(opts.RecModelPath, opts.IntraOpNumThreads)
	if err != nil {
		detSess.Close()
		rt.Close()
		return nil, fmt.Errorf("ocr: load recognition model: %w", err)
	}
	if len(recSess.InputNames()) == 0 || len(recSess.OutputNames()) == 0 {
		recSess.Close()
		detSess.Close()
		rt.Close()
		return nil, fmt.Errorf("ocr: recognition model declares no inputs/outputs")
	}

	charset, err := loadCharset(opts.RecCharsetPath)
	if err != nil {
		recSess.Close()
		detSess.Close()
		rt.Close()
		return nil, fmt.Errorf("ocr: load charset: %w", err)
	}

	detOpts := opts.DetOptions
	if detOpts == (DetPreprocessOptions{}) {
		detOpts = DefaultDetPreprocessOptions()
	}
	recOpts := opts.RecOptions
	if recOpts == (RecPreprocessOptions{}) {
		recOpts = DefaultRecPreprocessOptions()
	}
	dbOpts := opts.DBOptions
	if dbOpts == (DBOptions{}) {
		dbOpts = DefaultDBOptions()
	}

	return &Engine{
		runtime:      rt,
		detSession:   detSess,
		detInputName: detSess.InputNames()[0], detOutputName: detSess.OutputNames()[0],
		recSession:   recSess,
		recInputName: recSess.InputNames()[0], recOutputName: recSess.OutputNames()[0],
		detOpts:    detOpts,
		recOpts:    recOpts,
		dbOpts:     dbOpts,
		charset:    charset,
		blankIndex: opts.BlankIndex,
	}, nil
}

// Close releases both sessions and the runtime. Safe to call once; the
// allodswg wiring is responsible for not calling into a closed Engine
// concurrently with Close (see its idle-timeout lifecycle).
func (e *Engine) Close() error {
	if e.recSession != nil {
		e.recSession.Close()
	}
	if e.detSession != nil {
		e.detSession.Close()
	}
	if e.runtime != nil {
		e.runtime.Close()
	}
	return nil
}

// Line is one detected, recognized text line, in original-image pixel
// coordinates.
type Line struct {
	Text       string
	Confidence float32
	Box        Box
}

// RecognizeText runs the full pipeline and returns extracted text, lines
// joined by "\n" in reading order (see sortBoxesReadingOrder).
func (e *Engine) RecognizeText(ctx context.Context, imageBytes []byte) (string, error) {
	lines, err := e.RecognizeLines(ctx, imageBytes)
	if err != nil {
		return "", err
	}
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = l.Text
	}
	return strings.Join(parts, "\n"), nil
}

// RecognizeLines runs detection then recognition on imageBytes (PNG/JPEG),
// returning one Line per detected text region that decoded to non-empty
// text, in reading order.
//
// NOTE: the assumed output tensor layouts below (detection: last two dims
// are [H, W]; recognition: [1, T, C]) match PaddleOCR's documented PP-OCRv5
// export shapes but are NOT YET VERIFIED against a real pinned model file -
// no ONNX artifact was available in this environment. Confirm via
// Session.OutputNames()/actual Run() output shapes against the real files
// before relying on this in production; this is the concrete task Milestone
// 6's golden test (blocked on sourcing that file) exists to catch.
func (e *Engine) RecognizeLines(ctx context.Context, imageBytes []byte) ([]Line, error) {
	img, _, err := image.Decode(bytes.NewReader(imageBytes))
	if err != nil {
		return nil, fmt.Errorf("ocr: decode image: %w", err)
	}

	boxes, err := e.detectBoxes(img)
	if err != nil {
		return nil, err
	}

	var lines []Line
	for _, box := range boxes {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		text, conf, ok := e.recognizeBox(img, box)
		if !ok || text == "" {
			continue
		}
		lines = append(lines, Line{Text: text, Confidence: conf, Box: box})
	}
	return lines, nil
}

func (e *Engine) detectBoxes(img image.Image) ([]Box, error) {
	data, shape, ratioH, ratioW, err := PreprocessDetection(img, e.detOpts)
	if err != nil {
		return nil, fmt.Errorf("ocr: detection preprocess: %w", err)
	}

	inTensor, err := e.runtime.NewFloat32Tensor(data, shape)
	if err != nil {
		return nil, fmt.Errorf("ocr: detection input tensor: %w", err)
	}
	defer inTensor.Close()

	outputs, err := e.detSession.Run(map[string]*ortapi.Tensor{e.detInputName: inTensor})
	if err != nil {
		return nil, fmt.Errorf("ocr: detection run: %w", err)
	}
	outTensor, ok := outputs[e.detOutputName]
	if !ok {
		return nil, fmt.Errorf("ocr: detection output %q missing from Run result", e.detOutputName)
	}
	defer outTensor.Close()

	outShape, err := outTensor.Shape()
	if err != nil {
		return nil, fmt.Errorf("ocr: detection output shape: %w", err)
	}
	if len(outShape) < 2 {
		return nil, fmt.Errorf("ocr: detection output has rank %d, want >= 2", len(outShape))
	}
	mapH := int(outShape[len(outShape)-2])
	mapW := int(outShape[len(outShape)-1])

	probData, err := outTensor.Float32Data()
	if err != nil {
		return nil, fmt.Errorf("ocr: detection output data: %w", err)
	}
	if len(probData) != mapH*mapW {
		return nil, fmt.Errorf("ocr: detection output has %d elements, want %d for a %dx%d map (unexpected output shape - verify against the actual model)", len(probData), mapH*mapW, mapH, mapW)
	}

	b := img.Bounds()
	return DetectBoxes(probData, mapH, mapW, ratioH, ratioW, b.Dx(), b.Dy(), e.dbOpts), nil
}

// recognizeBox runs recognition on one detected box. Returns ok=false for a
// box that fails to crop or run (e.g. a degenerate box) - callers should
// skip it rather than fail the whole scan for one bad detection.
func (e *Engine) recognizeBox(img image.Image, box Box) (text string, confidence float32, ok bool) {
	crop, err := cropWarp(img, box)
	if err != nil {
		return "", 0, false
	}

	data, shape, err := PreprocessRecognition(crop, e.recOpts)
	if err != nil {
		return "", 0, false
	}

	inTensor, err := e.runtime.NewFloat32Tensor(data, shape)
	if err != nil {
		return "", 0, false
	}
	defer inTensor.Close()

	outputs, err := e.recSession.Run(map[string]*ortapi.Tensor{e.recInputName: inTensor})
	if err != nil {
		return "", 0, false
	}
	outTensor, found := outputs[e.recOutputName]
	if !found {
		return "", 0, false
	}
	defer outTensor.Close()

	outShape, err := outTensor.Shape()
	if err != nil || len(outShape) != 3 {
		return "", 0, false // expected [1, T, C] - see RecognizeLines' verification note
	}
	timesteps := int(outShape[1])
	numClasses := int(outShape[2])

	probs, err := outTensor.Float32Data()
	if err != nil || len(probs) != timesteps*numClasses {
		return "", 0, false
	}

	text, confidence = CTCGreedyDecode(probs, timesteps, numClasses, e.charset, e.blankIndex)
	return text, confidence, true
}

// loadCharset reads one character/token per line from path, in class-index
// order. Trailing newline handling matches typical PaddleOCR dictionary
// files (no trailing blank entry from a final newline).
func loadCharset(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var charset []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		charset = append(charset, sc.Text())
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(charset) == 0 {
		return nil, fmt.Errorf("charset file %s is empty", path)
	}
	return charset, nil
}
