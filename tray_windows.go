package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"cliprecorder/internal/i18n"
	"cliprecorder/internal/recording"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// trayMenuItems are the items whose label or visibility follows the state of
// the app; the menu updates them each time it opens.
type trayMenuItems struct {
	record, pause, resume, stop *mygo.MenuItem
}

// trayMenu builds the right-click menu in the current language. Shortcuts sit
// in the accelerator column, where Windows right-aligns them.
func (a *app) trayMenu() *mygo.Menu {
	a.menuItems.record = &mygo.MenuItem{ID: "record", Label: i18n.T("开始录制"), Accelerator: "Ctrl+R", Click: func(*mygo.MenuItem, *mygo.Window) { a.begin(true) }}
	a.menuItems.pause = &mygo.MenuItem{ID: "pause", Label: i18n.T("暂停录制"), Accelerator: "F1", Hidden: true, Click: func(*mygo.MenuItem, *mygo.Window) { a.pauseRecording() }}
	a.menuItems.resume = &mygo.MenuItem{ID: "resume", Label: i18n.T("继续录制"), Accelerator: "F2", Hidden: true, Click: func(*mygo.MenuItem, *mygo.Window) { a.resumeRecording() }}
	a.menuItems.stop = &mygo.MenuItem{ID: "stop", Label: i18n.T("停止录制"), Accelerator: "Ctrl+Shift+T", Hidden: true, Click: func(*mygo.MenuItem, *mygo.Window) { a.stop() }}
	return mygo.NewMenu([]*mygo.MenuItem{
		{ID: "shot", Label: i18n.T("截图"), Accelerator: "Ctrl+I", Click: func(*mygo.MenuItem, *mygo.Window) { a.begin(false) }},
		a.menuItems.record,
		a.menuItems.pause,
		a.menuItems.resume,
		a.menuItems.stop,
		{ID: "ocr", Label: i18n.T("文字识别"), Accelerator: "Ctrl+B", Click: func(*mygo.MenuItem, *mygo.Window) { a.beginOCR() }},
		{ID: "translate", Label: i18n.T("框选翻译"), Accelerator: "Ctrl+T", Click: func(*mygo.MenuItem, *mygo.Window) { a.beginTranslate() }},
		{ID: "picker", Label: i18n.T("屏幕取色"), Accelerator: "Ctrl+Q", Click: func(*mygo.MenuItem, *mygo.Window) { a.beginColorPicker() }},
		{ID: "launcher", Label: i18n.T("启动应用"), Accelerator: "Alt+Space", Click: func(*mygo.MenuItem, *mygo.Window) { a.beginLauncher() }},
		// {Label: i18n.T("窗口切换"), Accelerator: "Ctrl+Alt+Space", Click: func(*mygo.MenuItem, *mygo.Window) { a.beginWindowSwitcher() }},
		mygo.Separator(),
		{ID: "shot-folder", Label: i18n.T("打开截图文件夹"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openShotFolder() }},
		{ID: "video-folder", Label: i18n.T("打开录屏文件夹"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openVideoFolder() }},
		mygo.Separator(),
		{ID: "settings", Label: i18n.T("设置…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.showSettings("") }},
		mygo.Separator(),
		{ID: "quit", Label: i18n.T("退出"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

// installTray wires the icon: a left click opens the quick panel, a right
// click the menu. The menu is set only while it shows, because a tray with a
// menu opens it on every click and never reports the left one.
func (a *app) installTray() error {
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: trayPNG(), ToolTip: a.trayToolTip()})
	if err != nil {
		return err
	}
	a.tray = tray
	tray.OnClick(a.toggleQuickPanel)
	tray.OnRightClick(func() {
		a.closeQuickPanel()
		menu := a.trayMenu()
		a.refreshTrayItems()
		tray.SetMenu(menu)
		tray.PopUpMenu()
		tray.SetMenu(nil)
	})
	return nil
}

func (a *app) trayToolTip() string {
	if a.job != nil && !a.job.start.IsZero() {
		elapsed := elapsedLabel(a.job.elapsed(time.Now()))
		if a.job.paused {
			return i18n.T("ClipRecorder · 已暂停 ") + elapsed
		}
		return i18n.T("ClipRecorder · 正在录制 ") + elapsed
	}
	return i18n.T("ClipRecorder · 单击打开面板，右键打开菜单")
}

// refreshTrayItems swaps start and stop recording, and keeps the tooltip on
// the elapsed time while a recording runs.
func (a *app) refreshTrayItems() {
	recordingNow := a.job != nil
	if a.menuItems.record != nil {
		a.menuItems.record.SetVisible(!recordingNow)
		a.menuItems.pause.SetVisible(recordingNow && !a.job.paused && !a.job.start.IsZero())
		a.menuItems.resume.SetVisible(recordingNow && a.job.paused)
		a.menuItems.stop.SetVisible(recordingNow)
		if recordingNow && !a.job.start.IsZero() {
			a.menuItems.stop.SetLabel(i18n.T("停止录制") + "  " + elapsedLabel(a.job.elapsed(time.Now())))
		}
	}
	if a.tray != nil {
		a.tray.SetToolTip(a.trayToolTip())
	}
}

// refreshTray follows a language change.
func (a *app) refreshTray() {
	if a.tray != nil {
		a.tray.SetToolTip(a.trayToolTip())
	}
	if a.quickPanel != nil {
		a.quickPanel.Invalidate()
	}
}

func elapsedLabel(d time.Duration) string {
	seconds := int(d.Seconds())
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func videoDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Videos", "ClipRecorder")
	return dir, os.MkdirAll(dir, 0o755)
}

func (a *app) openShotFolder() { a.openFolder(shotDir) }

func (a *app) openVideoFolder() { a.openFolder(videoDir) }

func (a *app) openFolder(dir func() (string, error)) {
	path, err := dir()
	if err == nil {
		err = mygo.Shell.OpenPath(path)
	}
	if err != nil {
		a.notify(i18n.T("打开文件夹失败"), err.Error())
	}
}

// --- Quick panel ---------------------------------------------------------

const quickPanelWidth, quickPanelHeight = 356, 300

func (a *app) toggleQuickPanel() {
	if a.quickPanel != nil {
		a.closeQuickPanel()
		return
	}
	w := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray: a.tray, Placement: mygo.PlacementTop, Gap: 8, Width: quickPanelWidth, Height: quickPanelHeight,
		Focusable: true, Shadow: true, Hidden: true,
		Content: ui.View(a.quickPanelView),
	})
	a.quickPanel = w
	disableWindowAnimation(w)
	w.OnBlur(func() {
		if a.quickPanel == w {
			w.Close()
		}
	})
	w.OnClosed(func() {
		if a.quickPanel == w {
			a.quickPanel = nil
		}
	})
	w.Show()
	w.Focus()
}

func (a *app) closeQuickPanel() {
	if a.quickPanel != nil {
		w := a.quickPanel
		a.quickPanel = nil
		w.Close()
	}
}

// runFromPanel closes the panel and runs action once it is off the screen:
// a capture started at once would freeze the panel into the shot.
func (a *app) runFromPanel(action func()) {
	a.closeQuickPanel()
	time.AfterFunc(120*time.Millisecond, func() { mygo.RunOnMain(action) })
}

type quickAction struct {
	icon     string
	label    string
	shortcut string
	danger   bool
	run      func()
}

func (a *app) quickActions() []quickAction {
	record := quickAction{icon: "record", label: i18n.T("录屏"), shortcut: "Ctrl+R", run: func() { a.begin(true) }}
	if a.job != nil {
		label := i18n.T("停止录制")
		if !a.job.start.IsZero() {
			elapsed := elapsedLabel(a.job.elapsed(time.Now()))
			if a.job.paused {
				label = i18n.T("已暂停") + " " + elapsed
			} else {
				label = i18n.T("停止") + " " + elapsed
			}
		}
		record = quickAction{icon: "record_stop", label: label, shortcut: "Ctrl+Shift+T", danger: true, run: a.stop}
	}
	return []quickAction{
		{icon: "screenshot", label: i18n.T("截图"), shortcut: "Ctrl+I", run: func() { a.begin(false) }},
		record,
		{icon: "scan_text", label: i18n.T("文字识别"), shortcut: "Ctrl+B", run: a.beginOCR},
		{icon: "translate", label: i18n.T("框选翻译"), shortcut: "Ctrl+T", run: a.beginTranslate},
		{icon: "eyedropper", label: i18n.T("屏幕取色"), shortcut: "Ctrl+Q", run: a.beginColorPicker},
		{icon: "apps", label: i18n.T("启动应用"), shortcut: "Alt+Space", run: a.beginLauncher},
	}
}

func (a *app) quickPanelView(c *ui.Context) {
	toolTheme(c)
	if c.Shortcut(0, ui.KeyEscape) {
		a.closeQuickPanel()
		return
	}
	if a.job != nil {
		c.After(time.Second)
	}
	ui.Column(c).Fill().Padding(14).Gap(12).Background(panelSurface).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Image(c, trayBitmap()).Size(18, 18)
			ui.Text(c, "ClipRecorder").Font(latinFont).FontSize(14).FontWeight(600).TextColor(ink).Grow(1)
			if iconButton(c.Key("panel-settings"), "settings", i18n.T("设置"), false).Clicked() {
				a.runFromPanel(func() { a.showSettings("") })
			}
		})
		ui.Grid(c).Columns(3).Gap(8).FillWidth().Children(func() {
			for _, action := range a.quickActions() {
				if quickTile(c.Key("tile-"+action.icon), action).Clicked() {
					run := action.run
					if action.icon == "record_stop" {
						a.closeQuickPanel()
						run()
					} else {
						a.runFromPanel(run)
					}
				}
			}
		})
		ui.Row(c).Gap(8).FillWidth().Children(func() {
			if quickLink(c.Key("shot-folder"), "image_multiple", i18n.T("截图文件夹")).Grow(1).Clicked() {
				a.closeQuickPanel()
				a.openShotFolder()
			}
			if quickLink(c.Key("video-folder"), "video_clip", i18n.T("录屏文件夹")).Grow(1).Clicked() {
				a.closeQuickPanel()
				a.openVideoFolder()
			}
		})
	})
}

func quickTile(c *ui.Context, action quickAction) ui.Element {
	b := ui.ButtonBase(c).Height(92).Radius(controlRadius).Cursor(ui.CursorPointer).FocusRing(false).Label(action.label)
	fill, edge := ui.RGBA(255, 255, 255, 0.045), ui.RGBA(255, 255, 255, 0.07)
	iconColor := ice
	if action.danger {
		iconColor = recordRed
	}
	if b.Pressed() {
		fill = ui.RGBA(255, 255, 255, 0.03)
	} else if b.Hovered() {
		fill = ui.RGBA(255, 255, 255, 0.09)
	}
	b.Background(fill).Border(1, edge).Children(func() {
		ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Gap(5).PassThrough().Children(func() {
			ui.Icon(c, icon(action.icon, false)).Size(24, 24).TextColor(iconColor).PassThrough()
			ui.Text(c, action.label).FontSize(12).FontWeight(500).TextColor(ink).SingleLine().PassThrough()
			ui.Text(c, action.shortcut).Font(latinFont).FontSize(10).TextColor(muted).SingleLine().PassThrough()
		})
	})
	return b
}

func quickLink(c *ui.Context, name, label string) ui.Element {
	b := ui.ButtonBase(c).Height(34).Padding(0, 10).Gap(8).Radius(controlRadius).Cursor(ui.CursorPointer).FocusRing(false).AlignItems(ui.Center).Label(label)
	fill := ui.Transparent
	if b.Hovered() {
		fill = ui.RGBA(255, 255, 255, 0.07)
	}
	b.Background(fill).Children(func() {
		ui.Icon(c, icon(name, false)).Size(16, 16).TextColor(muted).PassThrough()
		ui.Text(c, label).FontSize(12).TextColor(ink).SingleLine().PassThrough()
	})
	return b
}

// trayBitmapCache is the tray glyph as a bitmap for in-app headers.
var trayBitmapCache *ui.Bitmap

func trayBitmap() *ui.Bitmap {
	if trayBitmapCache == nil {
		bitmap, err := ui.DecodeBitmap(trayPNG())
		if err != nil {
			log.Print(err)
			return nil
		}
		trayBitmapCache = bitmap
	}
	return trayBitmapCache
}

// gifAvailable reports whether recordings can also be exported as GIF: the
// export needs ffmpeg.exe on PATH.
func gifAvailable() bool { return recording.GIFEncoderAvailable() }
