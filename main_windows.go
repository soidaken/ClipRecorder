package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"time"

	"cliprecorder/internal/capture"
	"cliprecorder/internal/i18n"
	"cliprecorder/internal/recording"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type app struct {
	nativeLanguage                string
	tray                          *mygo.Tray
	menuItems                     trayMenuItems
	quickPanel                    *mygo.Window
	settings                      *settingsWindow
	prefs                         prefs
	resultCard                    *resultCard
	pins                          []*pinnedShot
	selection                     *selection
	job                           *recordJob
	gifExports                    int
	quitting                      bool
	translation                   *translationOverlay
	keyDialog                     *keyDialog
	picker                        *colorPicker
	launcher                      *launcher
	switcher                      *windowSwitcher
	switcherOverlay               *mygo.Window
	switcherBounds                image.Rectangle
	switcherWarmFrame             *windowSwitcher
	switchWindowCache             []switchWindow
	switchPreviewCache            map[uintptr]cachedWindowPreview
	switchCurrent, switchPrevious uintptr
	launcherCache                 launcherCache
}
type recordJob struct {
	cancel    context.CancelFunc
	ctrl      *recording.Controller
	window    *mygo.Window
	start     time.Time
	paused    bool
	stopping  bool
	exportGIF bool
	options   recording.Options
	encoder   recording.EncoderInfo
	// thumb is the first frame, for the result card.
	thumb image.Image
}

func (j *recordJob) elapsed(now time.Time) time.Duration {
	if j.ctrl != nil {
		return j.ctrl.Elapsed(now)
	}
	if j.start.IsZero() {
		return 0
	}
	return max(time.Duration(0), now.Sub(j.start))
}

// setPrefs stores changed preferences and keeps them as the new defaults.
func (a *app) setPrefs(p prefs) {
	p.save(a.prefs)
	a.prefs = p
	if a.settings != nil {
		a.settings.window.Invalidate()
	}
}

func main() {
	startupLog("start, args=%q", os.Args[1:])
	defer func() {
		if r := recover(); r != nil {
			startupLog("panic: %v", r)
			panic(r)
		}
	}()
	mygo.App.SetName("ClipRecorder")
	// Native windows (settings, dialogs) follow the system's light or dark
	// mode; the capture overlays keep their own dark look over any content.
	mygo.Theme.SetSource(mygo.ThemeSystem)
	if !mygo.App.RequestSingleInstanceLock() {
		startupLog("another instance owns the lock, exiting")
		return
	}
	startupLog("lock acquired")
	// The installer asks a running instance to quit this way: it is a tray app
	// with no main window, so closing its windows would never end the process.
	// Reaching this point means we own the lock, so there is nothing to quit.
	if hasArg(os.Args[1:], "--quit") {
		startupLog("--quit with no running instance")
		return
	}
	a := &app{nativeLanguage: i18n.SystemLanguageTag()}
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		if hasArg(args, "--quit") {
			mygo.App.Quit() // Finishes an active recording before quitting.
		}
	})
	mygo.App.OnWindowAllClosed(func() {}) // Remain in the tray between captures.
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if a.job != nil || a.gifExports > 0 {
			e.PreventDefault()
			a.quitting = true
			a.stop()
		}
	})
	mygo.App.WhenReady(func() {
		startupLog("ready")
		a.prefs = loadPrefs()
		// Switching to English after a pause in typing is parked for now: the
		// watcher stays in ime_windows.go but is neither installed nor offered.
		// imeWatch.enabled.Store(loadIMEIdlePref())
		// imeWatch.install()
		i18n.Load()
		if err := a.installTray(); err != nil {
			startupLog("tray failed: %v", err)
			log.Print(err)
			mygo.App.Quit()
			return
		}
		for _, shortcut := range []struct {
			key    string
			action func()
		}{
			{"Alt+Space", a.beginLauncher},
			// {"Ctrl+Alt+Space", a.beginWindowSwitcher},
			{"Ctrl+I", func() { a.begin(false) }},
			{"Ctrl+R", func() { a.begin(true) }},
			{"Ctrl+T", a.beginTranslate},
			{"Ctrl+Q", a.beginColorPicker},
			{"Ctrl+B", a.beginOCR},
			{"Ctrl+Shift+T", a.stop},
		} {
			if err := mygo.GlobalShortcut.Register(shortcut.key, shortcut.action); err != nil {
				startupLog("shortcut %s: %v", shortcut.key, err)
				a.notify(i18n.T("快捷键注册失败"), i18n.Tf("%s: %v，可从托盘菜单操作", shortcut.key, err))
				shortcutErrors[shortcut.key] = err.Error()
			}
		}
		// a.warmWindowSwitcher()
		// a.installAltTab()
		a.warmLauncher()
		// A bounded real-window smoke check for local development.
		if len(os.Args) > 1 && (os.Args[1] == "--smoke" || os.Args[1] == "--smoke-record") {
			a.begin(os.Args[1] == "--smoke-record")
			go func() { time.Sleep(2 * time.Second); mygo.App.Quit() }()
		}
	})
	startupLog("entering the event loop")
	if err := mygo.App.Run(); err != nil {
		startupLog("event loop failed: %v", err)
		log.Fatal(err)
	}
	startupLog("exiting")
}

// shortcutErrors keeps the global shortcuts that could not be registered,
// so the settings window can point them out.
var shortcutErrors = map[string]string{}

func (a *app) notify(title, body string) {
	log.Printf("%s: %s", title, body)
	go func() {
		if err := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body, Silent: true}).Show(); err != nil {
			log.Print(err)
		}
	}()
}
func (a *app) begin(record bool) {
	a.beginSelection(record, false)
}

func (a *app) beginSelection(record, translate bool) { a.beginSelectionMode(record, translate, false) }

func (a *app) beginOCR() { a.beginSelectionMode(false, false, true) }

func (a *app) beginSelectionMode(record, translate, ocr bool) {
	if a.selection != nil || a.keyDialog != nil || a.picker != nil {
		return
	}
	// Screenshots and translation work during a recording; only a second
	// recording has to wait.
	if record && a.job != nil {
		a.notify(i18n.T("正在录制"), i18n.T("请先停止当前录制（Ctrl+Shift+T）再开始新的录制"))
		return
	}
	a.closeTranslation()
	a.closeQuickPanel()
	a.closeResultCard()
	bounds := capture.Desktop()
	// The windows under the pointer are read before the overlay covers them;
	// the monitors come last, as the target where no window is.
	windows := append(visibleWindowRects(bounds), monitorRects()...)
	snapshot, err := capture.Snapshot(bounds)
	if err != nil {
		a.notify(i18n.T("截图失败"), err.Error())
		return
	}
	s := &selection{app: a, record: record, translate: translate, ocr: ocr, desktop: bounds, snapshot: snapshot, bitmap: ui.NewBitmap(snapshot).Pixelated(),
		windowRects: windows}
	s.applyPrefs(a.prefs)
	a.selection = s
	s.window = mygo.NewWindow(mygo.WindowOptions{
		Title: i18n.T("ClipRecorder · 选择区域"), Content: ui.View(s.view), Hidden: true,
		Frameless: true, AlwaysOnTop: true, SkipTaskbar: true, DisableResize: true, DisableShadow: true,
		Width: 800, Height: 600, BackgroundColor: "#101419",
	})
	disableWindowAnimation(s.window)
	placePhysical(s.window, bounds)
	s.scale = windowScale(s.window)
	s.window.OnClosed(func() {
		if s.probeTimer != nil {
			s.probeTimer.Stop()
		}
		if a.selection == s {
			a.selection = nil
		}
	})
	s.window.Show()
	s.window.Focus()
}
func (a *app) record(rect image.Rectangle, options recording.Options, exportGIF bool, thumb image.Image) {
	path, err := recording.OutputPath()
	if err != nil {
		a.notify(i18n.T("录屏失败"), err.Error())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ctrl := recording.NewController()
	j := &recordJob{cancel: cancel, ctrl: ctrl, options: options, exportGIF: exportGIF, thumb: thumb}
	a.job = j
	j.window = mygo.NewWindow(mygo.WindowOptions{
		Title: i18n.T("ClipRecorder · 正在录制"), Content: ui.View(func(c *ui.Context) { a.recordView(c, j) }),
		Hidden: true, Width: recordingBarWidth, Height: recordingBarHeight, Frameless: true, Panel: true, AlwaysOnTop: true, SkipTaskbar: true,
		DisableResize: true, DisableMaximize: true,
		// Transparent window: the rounded bar paints itself, and the corners
		// stay fully transparent instead of showing the window background.
		Transparent: true,
	})
	// Only hide the bar from captures when it sits inside the recorded region:
	// content protection also hides it from remote desktop and screen sharing,
	// so it is worth avoiding.
	if bar := placeRecordingBar(j.window, rect); bar.Overlaps(rect) {
		j.window.SetContentProtection(true)
	}
	j.window.OnClose(func(e *mygo.CloseEvent) { e.PreventDefault(); a.stop() })
	j.window.ShowInactive()
	a.registerRecordingShortcuts(j)
	a.refreshTrayItems()
	go func() {
		err := recording.RecordWithController(ctx, rect, path, options, ctrl, func(info recording.EncoderInfo) {
			started := time.Now()
			mygo.RunOnMain(func() { j.encoder = info; j.start = started; j.window.Invalidate(); a.refreshTrayItems() })
		})
		cancel()
		mygo.RunOnMain(func() {
			duration := j.elapsed(time.Now())
			unregisterRecordingShortcuts()
			a.job = nil
			a.refreshTrayItems()
			// Destroy bypasses the close listener that asks an active recording to stop.
			j.window.Destroy()
			if err != nil {
				a.notify(i18n.T("录屏失败"), err.Error())
			} else {
				// One quiet card offers what to do with the file; nothing is
				// copied or opened behind the user's back.
				a.showResultCard(resultCardOptions{kind: resultVideo, path: path, thumb: j.thumb,
					title: i18n.T("录屏已保存") + " · " + elapsedLabel(duration)})
				if j.exportGIF {
					a.exportRecordingGIF(path, j.thumb)
				}
			}
			if a.quitting && a.gifExports == 0 {
				mygo.App.Quit()
			}
		})
	}()
}

// F1 pauses and F2 resumes only while a recording is running, so other apps
// keep their own F1/F2 shortcuts the rest of the time.
func (a *app) registerRecordingShortcuts(j *recordJob) {
	if err := mygo.GlobalShortcut.Register("F1", func() {
		if a.job == j {
			a.pauseRecording()
		}
	}); err != nil {
		log.Print("注册 F1 暂停录制失败: ", err)
	}
	if err := mygo.GlobalShortcut.Register("F2", func() {
		if a.job == j {
			a.resumeRecording()
		}
	}); err != nil {
		log.Print("注册 F2 继续录制失败: ", err)
	}
}

func unregisterRecordingShortcuts() {
	mygo.GlobalShortcut.Unregister("F1")
	mygo.GlobalShortcut.Unregister("F2")
}

func (a *app) pauseRecording() {
	j := a.job
	if j == nil || j.stopping || j.paused || j.start.IsZero() {
		return
	}
	if j.ctrl != nil && !j.ctrl.Pause() {
		return
	}
	j.paused = true
	if j.window != nil {
		j.window.Invalidate()
	}
	a.refreshTrayItems()
}

func (a *app) resumeRecording() {
	j := a.job
	if j == nil || j.stopping || !j.paused {
		return
	}
	if j.ctrl != nil && !j.ctrl.Resume() {
		return
	}
	j.paused = false
	if j.window != nil {
		j.window.Invalidate()
	}
	a.refreshTrayItems()
}

func (a *app) stop() {
	if a.job == nil || a.job.stopping {
		return
	}
	a.job.stopping = true
	unregisterRecordingShortcuts()
	elapsed := a.job.elapsed(time.Now())
	a.job.exportGIF = a.job.exportGIF && elapsed > 0 && elapsed <= recording.GIFMaxDuration
	a.job.cancel()
	if a.job.window != nil {
		a.job.window.Invalidate()
	}
}

// recordView is the floating bar of a recording: state, time, Pause/Resume
// and Stop. The parameters stay out of sight in the tooltip.
func (a *app) recordView(c *ui.Context, j *recordJob) {
	toolTheme(c)
	now := time.Now()
	root := ui.Row(c).Fill().Padding(0, 10, 0, 14).Gap(8).Radius(panelRadius).AlignItems(ui.Center).
		Background(ui.RGBA(30, 36, 44, 0.96)).Border(1, ui.RGBA(255, 255, 255, 0.16)).DragWindow()
	root.Children(func() {
		label := i18n.T("准备录制…")
		dot := muted
		textColor := ink
		if !j.start.IsZero() {
			elapsed := j.elapsed(now)
			label = elapsedLabel(elapsed)
			if j.paused {
				dot, textColor = pauseAmber, ui.RGBA(242, 245, 248, 0.72)
			} else {
				dot = recordRed
				c.After(time.Second - elapsed%time.Second)
			}
		}
		if j.stopping {
			label, dot, textColor = i18n.T("正在保存…"), muted, ink
		}
		detail := fmt.Sprintf("%s · %d fps · %s · %s", i18n.T(j.encoder.Label()), j.options.FPS, i18n.T(j.options.Quality.Label()), i18n.T(j.options.AudioLabel()))
		if j.paused {
			detail = i18n.T("已暂停") + " · " + detail
		}
		if j.exportGIF {
			detail += " · GIF"
		}
		ui.Row(c).Grow(1).Gap(9).AlignItems(ui.Center).Tooltip(detail).Children(func() {
			ui.Box(c).Size(10, 10).Radius(5).Background(dot)
			ui.Text(c, label).Font(latinFont).FontSize(18).FontWeight(600).FontFeatures("tnum").TextColor(textColor).SingleLine()
		})
		if recordingPauseButton(c, j.paused, !j.stopping && !j.start.IsZero()).Clicked() {
			if j.paused {
				a.resumeRecording()
			} else {
				a.pauseRecording()
			}
		}
		if recordingStopButton(c, !j.stopping).Clicked() {
			a.stop()
		}
	})
}

func trayPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	ink := color.RGBA{76, 194, 255, 255}
	for y := 4; y < 28; y++ {
		for x := 4; x < 28; x++ {
			if (x < 7 || x >= 25) && (y < 12 || y >= 20) || (y < 7 || y >= 25) && (x < 12 || x >= 20) {
				img.SetRGBA(x, y, ink)
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func hasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

// imeIdleItem toggles switching to English after a pause in typing. It is
// not offered while the feature is parked; see WhenReady in main.
func imeIdleItem() *mygo.MenuItem {
	item := &mygo.MenuItem{ID: "ime-idle", Label: i18n.T("6 秒无键盘输入后切换英文输入法"), Type: mygo.MenuItemCheckbox, Checked: imeWatch.enabled.Load()}
	item.Click = func(item *mygo.MenuItem, _ *mygo.Window) {
		enabled := item.IsChecked()
		imeWatch.enabled.Store(enabled)
		imeWatch.lastKey.Store(time.Now().UnixNano())
		imeWatch.done.Store(false)
		if err := saveIMEIdlePrefFunc(enabled); err != nil {
			log.Print("保存输入法切换设置失败: ", err)
		}
	}
	return item
}
