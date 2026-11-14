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
	"path/filepath"
	"time"

	"cliprecorder/internal/autostart"
	"cliprecorder/internal/capture"
	"cliprecorder/internal/i18n"
	"cliprecorder/internal/recording"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type app struct {
	nativeLanguage string
	tray           *mygo.Tray
	startupItem    *mygo.MenuItem
	syncItem       *mygo.MenuItem
	selection      *selection
	job            *recordJob
	quitting       bool
	translation    *translationOverlay
	keyDialog      *keyDialog
	picker         *colorPicker
	launcher       *launcher
	// shotSaveFile writes every confirmed shot to disk. Copying the path itself
	// is a per-shot checkbox in the selection toolbar.
	shotSaveFile bool
}
type recordJob struct {
	cancel   context.CancelFunc
	window   *mygo.Window
	start    time.Time
	stopping bool
	options  recording.Options
	encoder  recording.EncoderInfo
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
	mygo.Theme.SetSource(mygo.ThemeDark)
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
		if a.job != nil {
			e.PreventDefault()
			a.quitting = true
			a.stop()
		}
	})
	mygo.App.WhenReady(func() {
		startupLog("ready")
		a.shotSaveFile = true
		imeWatch.enabled.Store(loadIMEIdlePref())
		imeWatch.install()
		i18n.Load()
		if syncEnabledAtStart() {
			if err := startClipboardSync(); err != nil {
				syncDebug("start error: " + err.Error())
				log.Print("剪贴板同步开启失败: ", err)
			}
		} else {
			syncDebug("disabled at start")
		}
		a.startupItem = a.autostartMenuItem()
		var err error
		a.tray, err = mygo.NewTray(mygo.TrayOptions{Icon: trayPNG(), ToolTip: i18n.T("ClipRecorder · Ctrl+I 截图 / Ctrl+R 录制 / Ctrl+T 翻译"), Menu: a.trayMenu()})
		if err != nil {
			startupLog("tray failed: %v", err)
			log.Print(err)
			mygo.App.Quit()
			return
		}
		a.tray.OnRightClick(func() {
			if enabled, autostartErr := autostart.New().Enabled(); autostartErr == nil {
				a.startupItem.SetChecked(enabled)
			}
			if a.syncItem != nil {
				a.syncItem.SetChecked(syncClip.running)
			}
		})
		for _, shortcut := range []struct {
			key    string
			action func()
		}{
			{"Alt+Space", a.beginLauncher},
			{"Ctrl+I", func() { a.begin(false) }},
			{"Ctrl+R", func() { a.begin(true) }},
			{"Ctrl+T", a.beginTranslate},
			{"Ctrl+Q", a.beginColorPicker},
			{"Ctrl+B", a.beginOCR},
			{"Ctrl+Shift+T", a.stop},
		} {
			if err = mygo.GlobalShortcut.Register(shortcut.key, shortcut.action); err != nil {
				startupLog("shortcut %s: %v", shortcut.key, err)
				a.notify(i18n.T("快捷键注册失败"), i18n.Tf("%s: %v，可从托盘菜单操作", shortcut.key, err))
			} else if shortcut.key == "Alt+Space" {
				startupLog("shortcut %s registered", shortcut.key)
			}
		}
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
		a.notify("正在录制", i18n.T("请先停止当前录制（Ctrl+Shift+T）再开始新的录制"))
		return
	}
	a.closeTranslation()
	bounds := capture.Desktop()
	snapshot, err := capture.Snapshot(bounds)
	if err != nil {
		a.notify(i18n.T("截图失败"), err.Error())
		return
	}
	s := &selection{app: a, record: record, translate: translate, ocr: ocr, desktop: bounds, snapshot: snapshot, bitmap: ui.NewBitmap(snapshot), options: recording.DefaultOptions(), fpsIndex: 1, quality: qualityMedium}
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
func (a *app) record(rect image.Rectangle, options recording.Options) {
	path, err := recording.OutputPath()
	if err != nil {
		a.notify(i18n.T("录屏失败"), err.Error())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &recordJob{cancel: cancel, options: options}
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
	go func() {
		err := recording.Record(ctx, rect, path, options, func(info recording.EncoderInfo) {
			mygo.RunOnMain(func() { j.encoder = info; j.start = time.Now(); j.window.Invalidate() })
		})
		cancel()
		mygo.RunOnMain(func() {
			a.job = nil
			// Destroy bypasses the close listener that asks an active recording to stop.
			j.window.Destroy()
			if err != nil {
				a.notify(i18n.T("录屏失败"), err.Error())
			} else {
				a.notify(i18n.T("录屏已保存"), path)
				// The saved file's absolute path goes to the clipboard, so it can
				// be pasted straight into a chat or a terminal.
				if clipErr := copyTextToClipboard(path); clipErr != nil {
					log.Print("复制录屏路径失败: ", clipErr)
				}
				if openErr := mygo.Shell.OpenPath(filepath.Dir(path)); openErr != nil {
					a.notify(i18n.T("打开存放目录失败"), i18n.Tf("文件已保存至 %s：%v", path, openErr))
				}
			}
			if a.quitting {
				mygo.App.Quit()
			}
		})
	}()
}
func (a *app) stop() {
	if a.job == nil || a.job.stopping {
		return
	}
	a.job.stopping = true
	a.job.cancel()
	a.job.window.Invalidate()
}
func (a *app) recordView(c *ui.Context, j *recordJob) {
	toolTheme(c)
	// Just shy of opaque: the transparent window shows no plate behind the
	// corners, while the bar keeps its text readable over any content.
	top, bottom := ui.RGBA(41, 48, 57, 0.96), ui.RGBA(26, 32, 40, 0.94)
	root := ui.Row(c).Fill().Padding(13, 18).Gap(18).Radius(12).
		Gradient(top, bottom, 180).Border(1, ui.RGBA(255, 255, 255, 0.22)).
		InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, 0.12)).DragWindow()
	root.Children(func() {
		label := i18n.T("准备录制…")
		status := i18n.T("准备中")
		if !j.start.IsZero() {
			status = i18n.T("录制中 · ") + i18n.T(j.encoder.Label())
			seconds := int(time.Since(j.start).Seconds())
			label = fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
			c.After(time.Second)
		}
		if j.stopping {
			label = i18n.T("正在保存…")
			status = i18n.T("收尾中")
		}
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Row(c).Gap(7).Children(func() {
				color := ui.RGB(255, 126, 138)
				if j.stopping || j.start.IsZero() {
					color = muted
				}
				ui.Box(c).Size(6, 6).Radius(3).Background(color)
				ui.Text(c, status).FontSize(11).TextColor(muted).Tooltip(j.encoder.Name)
			})
			ui.Text(c, label).Font("Segoe UI, Microsoft YaHei UI").FontSize(24).FontWeight(500).FontFeatures("tnum").TextColor(ink)
			ui.Text(c, fmt.Sprintf("%d fps · %s · %s", j.options.FPS, i18n.T(j.options.Quality.Label()), i18n.T(j.options.AudioLabel()))).FontSize(11).TextColor(muted)
		})
		ui.Box(c).Width(1).Height(42).Background(ui.RGBA(255, 255, 255, 0.12)).PassThrough()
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

// saveShotItem toggles writing a file copy (and its path on the clipboard)
// for every confirmed shot.
func saveShotItem(a *app) *mygo.MenuItem {
	// A real checkbox item: MyGo flips Checked before calling Click, and the
	// menu shows the new state when it opens again.
	item := &mygo.MenuItem{ID: "save-shot", Label: i18n.T("截图保存文件"), Type: mygo.MenuItemCheckbox, Checked: a.shotSaveFile}
	item.Click = func(item *mygo.MenuItem, _ *mygo.Window) {
		a.shotSaveFile = item.IsChecked()
	}
	return item
}

// imeIdleItem toggles switching to English after a pause in typing.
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

// trayMenu builds the tray menu in the current language. It is rebuilt when the
// language changes.
func (a *app) trayMenu() *mygo.Menu {
	// Rebuilt with the menu, so its labels follow the language too. The items
	// are built first: the literal below would otherwise read a.syncItem before
	// syncMenuItem had a chance to set it.
	a.startupItem = a.autostartMenuItem()
	syncItem := syncMenuItem(a)
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: i18n.T("启动应用  ·  Alt+Space"), Click: func(*mygo.MenuItem, *mygo.Window) { a.beginLauncher() }},
		{Label: i18n.T("截图  ·  Ctrl+I"), Click: func(*mygo.MenuItem, *mygo.Window) { a.begin(false) }},
		{Label: i18n.T("开始录制  ·  Ctrl+R"), Click: func(*mygo.MenuItem, *mygo.Window) { a.begin(true) }},
		{Label: i18n.T("框选翻译  ·  Ctrl+T"), Click: func(*mygo.MenuItem, *mygo.Window) { a.beginTranslate() }},
		{Label: i18n.T("屏幕取色  ·  Ctrl+Q"), Click: func(*mygo.MenuItem, *mygo.Window) { a.beginColorPicker() }},
		{Label: i18n.T("文字识别  ·  Ctrl+B"), Click: func(*mygo.MenuItem, *mygo.Window) { a.beginOCR() }},
		{Label: i18n.T("停止录制  ·  Ctrl+Shift+T"), Click: func(*mygo.MenuItem, *mygo.Window) { a.stop() }},
		mygo.Separator(),
		a.startupItem,
		saveShotItem(a),
		syncItem,
		syncPairingMenuItem(a),
		imeIdleItem(),
		{Label: i18n.T("设置 DeepSeek Key…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.showKeyDialog(nil) }},
		mygo.Separator(),
		languageItem(a),
		mygo.Separator(),
		{Label: i18n.T("退出"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

// languageItem is the submenu for the interface language.
func languageItem(a *app) *mygo.MenuItem {
	var items []*mygo.MenuItem
	for _, lang := range i18n.Languages {
		language := lang
		item := &mygo.MenuItem{ID: "lang-" + string(language), Label: language.Label(), Type: mygo.MenuItemRadio, Checked: i18n.Current() == language}
		item.Click = func(*mygo.MenuItem, *mygo.Window) {
			if err := i18n.Set(language); err != nil {
				log.Print("保存语言设置失败: ", err)
			}
			a.refreshTray()
		}
		items = append(items, item)
	}
	return &mygo.MenuItem{Label: i18n.T("语言"), Submenu: items}
}

// refreshTray re-renders the tray menu after the language changed.
func (a *app) refreshTray() {
	if a.tray == nil {
		return
	}
	a.tray.SetMenu(a.trayMenu())
	a.tray.SetToolTip(i18n.T("ClipRecorder · Ctrl+I 截图 / Ctrl+R 录制 / Ctrl+T 翻译"))
}
