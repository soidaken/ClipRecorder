package main

import (
	"cliprecorder/internal/recording"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSelectionDragAndMove(t *testing.T) {
	for _, scale := range []float64{1, 1.5, 2} {
		img := image.NewRGBA(image.Rect(0, 0, 2400, 1500))
		s := &selection{desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: scale}
		tt := ui.NewTester(s.view, 1200, 750)
		tt.Press(300, 100)
		tt.Move(700, 300)
		tt.Release(700, 300)
		if !s.selected || s.dragging {
			t.Fatalf("selection not completed at scale %v: %+v", scale, s)
		}
		want := image.Rect(int(300*scale), int(100*scale), int(700*scale), int(300*scale))
		if got := s.physicalRect(); got != want {
			t.Fatalf("physical region: got %v want %v", got, want)
		}
		if !tt.HasText("复制") {
			t.Fatal("copy button missing")
		}
		// A press outside the chosen region must not start over.
		before := s.physicalRect()
		tt.Press(900, 150)
		tt.Move(800, 50)
		tt.Release(800, 50)
		if got := s.physicalRect(); got != before {
			t.Fatalf("outside click changed the region: %v", got)
		}
		// Dragging from inside moves the region as a whole.
		tt.Press(400, 200)
		tt.Move(450, 240)
		tt.Release(450, 240)
		if s.rect.X != 350 || s.rect.Y != 140 || s.rect.W != 400 || s.rect.H != 200 {
			t.Fatalf("inside drag must move the region: %+v", s.rect)
		}
	}
}

func TestClickSnapsToWindowUnderPointer(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1600, 1000))
	s := &selection{desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: 2,
		windowRects: []image.Rectangle{image.Rect(200, 100, 1000, 700), image.Rect(0, 0, 1600, 1000)}}
	tt := ui.NewTester(s.view, 800, 500)
	tt.Move(300, 200)
	if !s.hoverOK || s.hover != (ui.Rect{X: 100, Y: 50, W: 400, H: 300}) {
		t.Fatalf("hover target: ok=%v %+v", s.hoverOK, s.hover)
	}
	tt.Press(300, 200)
	tt.Release(300, 200)
	if !s.selected || s.physicalRect() != image.Rect(200, 100, 1000, 700) {
		t.Fatalf("a click must select the window: %v", s.physicalRect())
	}
	// Outside every window, the monitor is the target.
	s2 := &selection{desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: 2,
		windowRects: s.windowRects}
	tt = ui.NewTester(s2.view, 800, 500)
	tt.Press(700, 450)
	tt.Release(700, 450)
	if s2.physicalRect() != img.Bounds() {
		t.Fatalf("a click outside windows must take the monitor: %v", s2.physicalRect())
	}
}

func TestResizeHandles(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	s := &selection{desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: 1,
		selected: true, rect: ui.Rect{X: 300, Y: 100, W: 400, H: 300}}
	tt := ui.NewTester(s.view, 1200, 800)
	tt.Press(700, 250) // right edge
	tt.Move(760, 260)
	tt.Release(760, 260)
	if s.rect != (ui.Rect{X: 300, Y: 100, W: 460, H: 300}) {
		t.Fatalf("right edge: %+v", s.rect)
	}
	tt.Press(300, 100) // top-left corner
	tt.Move(250, 60)
	tt.Release(250, 60)
	if s.rect != (ui.Rect{X: 250, Y: 60, W: 510, H: 340}) {
		t.Fatalf("top-left corner: %+v", s.rect)
	}
	// An edge never crosses the opposite one.
	tt.Press(250, 200)
	tt.Move(1000, 200)
	tt.Release(1000, 200)
	if s.rect.X+s.rect.W != 760 || s.rect.W < 10 {
		t.Fatalf("left edge crossed the right one: %+v", s.rect)
	}
	// With a tool active, the edges belong to the drawing.
	s.rect = ui.Rect{X: 300, Y: 100, W: 400, H: 300}
	s.tool = toolPen
	if s.editableRegion() {
		t.Fatal("region must not be editable while a tool is active")
	}
}

func TestArrowKeysNudgeAndGrow(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	s := &selection{desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: 1,
		selected: true, rect: ui.Rect{X: 300, Y: 100, W: 400, H: 300}}
	tt := ui.NewTester(s.view, 1200, 800)
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyDown)
	if s.rect.X != 301 || s.rect.Y != 101 {
		t.Fatalf("arrows must move by one pixel: %+v", s.rect)
	}
	tt.Key(ui.Shift, ui.KeyRight)
	if s.rect.W != 401 || s.rect.X != 301 {
		t.Fatalf("Shift+arrow must grow: %+v", s.rect)
	}
}

func TestRecordingSelectsFirstThenShowsToolbar(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1400, 900))
	s := &selection{record: true, desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: 1,
		options: recording.DefaultOptions(), hardwareChecked: true, hardwareNames: []string{"测试硬件编码器"}}
	tt := ui.NewTester(s.view, 1400, 900)
	if tt.HasText("开始录制") || !tt.HasText("拖动框选录制区域，单击选中窗口 · Esc 取消") {
		t.Fatalf("recording must start with the selection, not a panel: %q", tt.Texts())
	}
	tt.Press(300, 100)
	tt.Move(900, 500)
	tt.Release(900, 500)
	// The probe would reset the check; the test stands in for its result.
	s.hardwareChecked, s.hardwareNames = true, []string{"测试硬件编码器"}
	s.probeParams = encoderParams{image.Pt(600, 400), func() recording.Options { o := s.options; o.Encoding = recording.EncodingAuto; return o }()}
	tt.Advance(0)
	for _, text := range []string{"系统声音", "麦克风", "30", "60", "标准", "高清", "极清", "开始录制", "硬编"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
	}
	if tt.HasText("编码方式") {
		t.Fatal("the encoder choice belongs to the settings window")
	}
	if err := tt.Click("系统声音"); err != nil {
		t.Fatal(err)
	}
	if s.options.SystemAudio {
		t.Fatal("system audio did not turn off")
	}
	if err := tt.Click("麦克风"); err != nil {
		t.Fatal(err)
	}
	if !s.options.Microphone {
		t.Fatal("microphone did not turn on")
	}
	if err := tt.Click("30"); err != nil {
		t.Fatal(err)
	}
	if s.options.FPS != 30 {
		t.Fatal("frame rate not updated")
	}
	if err := tt.Click("极清"); err != nil {
		t.Fatal(err)
	}
	if s.options.Quality != recording.QualityUltra || !s.selected {
		t.Fatal("quality not updated, or the region was lost")
	}
}

func TestEncoderCheckUpdatesHardwareChoice(t *testing.T) {
	s := &selection{options: recording.DefaultOptions()}
	s.options.Encoding = recording.EncodingHardware
	s.applyEncoderCheck(recording.EncoderInfo{Hardware: false, Name: "software"}, nil)
	if s.options.Encoding != recording.EncodingSoftware || !s.hardwareChecked || len(s.hardwareNames) != 0 {
		t.Fatal("unsupported parameters must switch a hardware selection to software")
	}
	s.applyEncoderCheck(recording.EncoderInfo{Hardware: true, Name: "test encoder"}, nil)
	if len(s.hardwareNames) != 1 || s.hardwareNames[0] != "test encoder" {
		t.Fatal("new parameters must restore hardware availability")
	}
	if s.options.Encoding != recording.EncodingSoftware {
		t.Fatal("an explicit software choice should be retained")
	}
}

func TestEncoderBadgeFollowsResolvedMode(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1400, 900))
	base := func() *selection {
		return &selection{record: true, desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: 1,
			selected: true, rect: ui.Rect{X: 300, Y: 100, W: 800, H: 500},
			options: recording.DefaultOptions(), hardwareChecked: true, hardwareNames: []string{"NVIDIA H.264 Encoder MFT"}}
	}
	s := base()
	if tt := ui.NewTester(s.view, 1400, 900); !tt.HasText("硬编") || tt.HasText("软编") {
		t.Fatalf("auto with hardware available must show 硬编")
	}
	s = base()
	s.options.Encoding = recording.EncodingSoftware
	if tt := ui.NewTester(s.view, 1400, 900); !tt.HasText("软编") || tt.HasText("硬编") {
		t.Fatalf("forced software must show 软编")
	}
	s = base()
	s.hardwareNames = nil
	if tt := ui.NewTester(s.view, 1400, 900); !tt.HasText("软编") {
		t.Fatalf("auto without hardware must show 软编")
	}
	s = base()
	s.hardwareError = errorStub{}
	if tt := ui.NewTester(s.view, 1400, 900); tt.HasText("硬编") || tt.HasText("软编") {
		t.Fatal("no badge while the encoder check failed")
	}
}

type errorStub struct{}

func (errorStub) Error() string { return "probe failed" }

func TestRecordingDragMovesSelection(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	s := &selection{record: true, desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: 1,
		options: recording.DefaultOptions(), hardwareChecked: true, hardwareNames: []string{"测试硬件编码器"},
		selected: true, rect: ui.Rect{X: 100, Y: 100, W: 400, H: 300}}
	tt := ui.NewTester(s.view, 1200, 900)
	tt.Press(200, 200)
	tt.Move(260, 240)
	tt.Release(260, 240)
	if s.rect.X != 160 || s.rect.Y != 140 || s.rect.W != 400 || s.rect.H != 300 {
		t.Fatalf("selection did not move as a whole: %+v", s.rect)
	}
	if s.moving {
		t.Fatal("moving must stop on release")
	}
	// Dragging past the screen edge keeps the region inside it.
	tt.Press(200, 200)
	tt.Move(0, 0)
	tt.Release(0, 0)
	if s.rect.X != 0 || s.rect.Y != 0 || s.rect.W != 400 || s.rect.H != 300 {
		t.Fatalf("move must stay on screen: %+v", s.rect)
	}
}

func TestLoupeFollowsPointerBeforeSelecting(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	s := &selection{desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img).Pixelated(), scale: 1}
	tt := ui.NewTester(s.view, 800, 600)
	tt.Move(200, 200)
	if !tt.HasText("#FFFFFF") && !hasDarkBlock(tt.Image(), 230, 230) {
		t.Fatal("the magnifier must show next to the pointer")
	}
}

// hasDarkBlock reports the loupe's dark info bar below the pixel grid.
func hasDarkBlock(img *image.RGBA, x, y int) bool {
	dark := 0
	for py := y + 115; py < y+150; py++ {
		for px := x; px < x+110; px++ {
			p := img.RGBAAt(px, py)
			if p.R < 50 && p.G < 50 && p.B < 60 {
				dark++
			}
		}
	}
	return dark > 100
}

type memoryPrefs map[string]int

func (m memoryPrefs) int(name string) (int, bool)   { v, ok := m[name]; return v, ok }
func (m memoryPrefs) setInt(name string, value int) { m[name] = value }

func TestPrefsRoundTripAndDefaults(t *testing.T) {
	previous := prefStore
	store := memoryPrefs{}
	prefStore = store
	t.Cleanup(func() { prefStore = previous })

	p := loadPrefs()
	if p != defaultPrefs() || !p.ShotSaveFile {
		t.Fatalf("defaults: %+v", p)
	}
	next := p
	next.ShotStyle, next.ShotQuality, next.RecordFPS, next.RecordMicrophone = styleDarkCard, qualityLow, 30, true
	next.save(p)
	if len(store) != 4 {
		t.Fatalf("only changed values are written: %v", store)
	}
	if got := loadPrefs(); got != next {
		t.Fatalf("round trip: %+v != %+v", got, next)
	}
	store[prefRecordFPS] = 45 // not a choice the toolbar offers
	if loadPrefs().RecordFPS != 60 {
		t.Fatal("invalid values must fall back to the default")
	}
	s := &selection{record: true}
	s.applyPrefs(next)
	if s.style != styleDarkCard || s.quality != qualityLow || s.options.FPS != 30 || !s.options.Microphone {
		t.Fatalf("toolbar must start from the preferences: %+v", s)
	}
}
