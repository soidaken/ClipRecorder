package main

import (
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"cliprecorder/internal/recording"

	"cliprecorder/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func TestScreenshotToolbarFollowsLanguage(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Use(previous) })
	for _, lang := range []i18n.Lang{i18n.EN, i18n.JA, i18n.ZHHant} {
		i18n.Use(lang)
		s := wideSelection()
		tt := ui.NewTester(s.view, 1400, 800)
		for _, source := range []string{"复制", "画笔", "箭头", "颜色", "更多选项"} {
			want := i18n.T(source)
			if want == source {
				t.Fatalf("%s: %q has no translation", lang, source)
			}
			if _, ok := tt.Find(want); !ok && !tt.HasText(want) {
				t.Fatalf("%s: toolbar is missing %q", lang, want)
			}
		}
		if tt.HasText("复制") {
			t.Fatalf("%s: Chinese label survived the switch", lang)
		}
	}
}

func TestRecordingToolbarFollowsLanguage(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Use(previous) })
	for _, lang := range []i18n.Lang{i18n.EN, i18n.JA} {
		i18n.Use(lang)
		img := image.NewRGBA(image.Rect(0, 0, 1400, 900))
		s := &selection{record: true, desktop: img.Bounds(), snapshot: img, bitmap: ui.NewBitmap(img), scale: 1,
			selected: true, rect: ui.Rect{X: 300, Y: 100, W: 800, H: 500}, options: recording.DefaultOptions(), hardwareChecked: true}
		tt := ui.NewTester(s.view, 1400, 900)
		for _, source := range []string{"系统声音", "麦克风", "标准", "高清", "极清", "开始录制", "自由比例"} {
			if want := i18n.T(source); !tt.HasText(want) {
				t.Fatalf("%s: recording toolbar is missing %q in %q", lang, want, tt.Texts())
			}
		}
		if tt.HasText("开始录制") || tt.HasText("系统声音") {
			t.Fatalf("%s: Chinese labels survived the switch", lang)
		}
	}
}

func TestTrayMenuFollowsLanguage(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Use(previous) })
	i18n.Use(i18n.JA)
	a := &app{}
	a.trayMenu()
	if a.menuItems.record.Label != "録画開始" || a.menuItems.stop.Label != "録画停止" {
		t.Fatalf("menu labels: %q %q", a.menuItems.record.Label, a.menuItems.stop.Label)
	}
	if a.menuItems.record.Accelerator != "Ctrl+R" || a.menuItems.stop.Accelerator != "Ctrl+Shift+T" {
		t.Fatal("shortcuts belong in the accelerator column")
	}
	a.refreshTrayItems()
	if !a.menuItems.record.IsVisible() || a.menuItems.stop.IsVisible() {
		t.Fatal("only Start shows while nothing records")
	}
	a.job = &recordJob{start: time.Now().Add(-5 * time.Second)}
	a.refreshTrayItems()
	if a.menuItems.record.IsVisible() || !a.menuItems.stop.IsVisible() || !strings.Contains(a.menuItems.stop.Label, "00:05") {
		t.Fatalf("recording: stop must show with the time: %q", a.menuItems.stop.Label)
	}
	i18n.Use(i18n.EN)
	if got := imeIdleItem().Label; got != "English after 6 s without typing" {
		t.Fatalf("english ime label: %q", got)
	}
}

func TestRecordingBarFollowsLanguage(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Use(previous) })
	i18n.Use(i18n.EN)

	a := &app{}
	job := &recordJob{start: time.Now().Add(-65 * time.Second), options: recording.DefaultOptions()}
	tt := ui.NewTester(func(c *ui.Context) { a.recordView(c, job) }, recordingBarWidth, recordingBarHeight)
	if !tt.HasText("Stop") || !tt.HasText("01:05") {
		t.Fatalf("bar must show Stop and the time: %q", tt.Texts())
	}
	if tt.HasText("停止") {
		t.Fatal("Chinese label survived the switch")
	}
}

// TestNoHardcodedChineseLabels keeps accessible labels and tooltips in the
// translation catalog: a literal here would stay Chinese in every language.
func TestNoHardcodedChineseLabels(t *testing.T) {
	hasCJK := func(s string) bool {
		for _, r := range s {
			if r >= 0x4e00 && r <= 0x9fff {
				return true
			}
		}
		return false
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`\.Label\("([^"]*)"\)`),
		regexp.MustCompile(`\.Tooltip\("([^"]*)"\)`),
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, pattern := range patterns {
			for _, match := range pattern.FindAllStringSubmatch(string(source), -1) {
				if hasCJK(match[1]) {
					t.Fatalf("%s hardcodes a Chinese label: %s", name, match[0])
				}
			}
		}
	}
}
