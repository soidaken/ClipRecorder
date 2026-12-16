package main

import (
	"os"
	"path/filepath"
	"strings"

	"cliprecorder/internal/autostart"
	"cliprecorder/internal/i18n"
	"cliprecorder/internal/recording"
	"cliprecorder/internal/translation"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// appVersion is set at build time with -ldflags "-X main.appVersion=…".
var appVersion = "dev"

// settingsWindow holds every option that used to crowd the tray menu. It is
// an ordinary window in the system's light or dark look, with Windows 11's
// Mica behind a navigation pane, as the system's own settings are.
type settingsWindow struct {
	window    *mygo.Window
	page      string
	autostart bool
	autoErr   string
	hasKey    bool
}

func (a *app) showSettings(page string) {
	if a.settings != nil {
		if page != "" {
			a.settings.page = page
		}
		a.settings.window.Show()
		a.settings.window.Focus()
		return
	}
	if page == "" {
		page = "general"
	}
	w := &settingsWindow{page: page}
	w.refresh()
	a.settings = w
	w.window = mygo.NewWindow(mygo.WindowOptions{
		Title: i18n.T("ClipRecorder 设置"), Width: 820, Height: 580, MinWidth: 640, MinHeight: 440, Hidden: true,
		Vibrancy: mygo.VibrancyMica,
		Content:  ui.View(func(c *ui.Context) { a.settingsView(c, w) }),
	})
	w.window.OnFocus(func() {
		// Other places may have changed these meanwhile.
		w.refresh()
		w.window.Invalidate()
	})
	w.window.OnClosed(func() {
		if a.settings == w {
			a.settings = nil
		}
	})
	w.window.Show()
	w.window.Focus()
}

func (w *settingsWindow) refresh() {
	enabled, err := autostart.New().Enabled()
	w.autostart, w.autoErr = enabled, ""
	if err != nil {
		w.autoErr = err.Error()
	}
	key, err := translation.LoadKey()
	w.hasKey = err == nil && key != ""
}

func settingsTheme(c *ui.Context) *ui.Theme {
	t := *c.Theme()
	t.Font = "Segoe UI Variable Text, Microsoft YaHei UI, Segoe UI"
	t.FontSize = 14
	t.Radius = 4
	c.SetTheme(&t)
	return c.Theme()
}

func (a *app) settingsView(c *ui.Context, w *settingsWindow) {
	t := settingsTheme(c)
	c.Root().Background(ui.Transparent)
	if !c.Vibrancy() {
		c.Root().Background(t.Background)
	}
	ui.Row(c).Fill().Children(func() {
		ui.Column(c).Width(240).FillHeight().Padding(16, 8, 16, 12).Gap(12).Children(func() {
			ui.Row(c).Gap(10).Padding(4, 10).AlignItems(ui.Center).Children(func() {
				ui.Image(c, trayBitmap()).Size(20, 20)
				ui.Text(c, "ClipRecorder").FontSize(14).FontWeight(600)
			})
			ui.Sidebar(c, &w.page, func() {
				ui.SidebarItem(c, "general", icon("settings", w.page == "general"), i18n.T("常规"))
				ui.SidebarItem(c, "shortcuts", icon("keyboard", w.page == "shortcuts"), i18n.T("快捷键"))
				ui.SidebarItem(c, "shot", icon("screenshot", w.page == "shot"), i18n.T("截图"))
				ui.SidebarItem(c, "record", icon("video", w.page == "record"), i18n.T("录屏"))
				ui.SidebarItem(c, "translate", icon("translate", w.page == "translate"), i18n.T("翻译"))
				ui.SidebarItem(c, "about", icon("info", w.page == "about"), i18n.T("关于"))
			}).FillWidth().Grow(1).Background(ui.Transparent)
		})
		ui.Scroll(c).Grow(1).FillHeight().Children(func() {
			ui.Column(c).FillWidth().Padding(28, 36, 28, 28).Gap(8).MaxWidth(760).Children(func() {
				switch w.page {
				case "shortcuts":
					a.settingsShortcuts(c, t)
				case "shot":
					a.settingsShot(c, t)
				case "record":
					a.settingsRecord(c, t)
				case "translate":
					a.settingsTranslate(c, t, w)
				case "about":
					a.settingsAbout(c, t)
				default:
					a.settingsGeneral(c, t, w)
				}
			})
		})
	})
}

func settingsTitle(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(28).FontWeight(600).Margin(0, 0, 12, 0)
}

func settingsGroup(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(14).FontWeight(600).Margin(16, 0, 4, 0)
}

// settingsCard is one row of a settings page: an icon, a title with an
// optional description, and the control on the right, as Windows 11 lays
// out its own settings.
func settingsCard(c *ui.Context, t *ui.Theme, iconName, title, description string, control func()) {
	ui.Row(c).FillWidth().MinHeight(68).Padding(12, 16).Gap(16).Radius(6).AlignItems(ui.Center).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		if iconName != "" {
			ui.Icon(c, icon(iconName, false)).Size(20, 20).TextColor(t.Text)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title)
			if description != "" {
				ui.Text(c, description).FontSize(12).TextColor(t.TextMuted).Wrap()
			}
		})
		if control != nil {
			ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(control)
		}
	})
}

func settingsSwitch(c *ui.Context, on *bool, label string) bool {
	before := *on
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		state := i18n.T("关")
		if *on {
			state = i18n.T("开")
		}
		ui.Text(c, state).FontSize(13)
		ui.Switch(c, on).Label(label)
	})
	return *on != before
}

// settingsSegmented picks one of labels; it reports a change.
func settingsSegmented(c *ui.Context, index *int, label string, labels ...string) bool {
	before := *index
	ui.Segmented(c, index, labels...).Label(label)
	return *index != before
}

func (a *app) settingsGeneral(c *ui.Context, t *ui.Theme, w *settingsWindow) {
	settingsTitle(c, i18n.T("常规"))
	desc := i18n.T("登录 Windows 后在托盘中待命")
	if w.autoErr != "" {
		desc = w.autoErr
	}
	settingsCard(c, t, "options", i18n.T("开机启动"), desc, func() {
		if settingsSwitch(c.Key("autostart"), &w.autostart, i18n.T("开机启动")) {
			path, err := os.Executable()
			if err == nil {
				err = autostart.New().SetEnabled(path, w.autostart)
			}
			if err != nil {
				w.autoErr = err.Error()
			}
			w.refresh()
		}
	})
	settingsCard(c, t, "globe", i18n.T("语言"), i18n.T("界面、托盘和通知使用的语言"), func() {
		labels := make([]string, len(i18n.Languages))
		current := i18n.Current().Label()
		for i, lang := range i18n.Languages {
			labels[i] = lang.Label()
		}
		choice := current
		if ui.Select(c.Key("language"), &choice, labels).Label(i18n.T("语言")).Width(180).Changed() || choice != current {
			for _, lang := range i18n.Languages {
				if lang.Label() == choice {
					_ = i18n.Set(lang)
				}
			}
			a.refreshTray()
			w.window.SetTitle(i18n.T("ClipRecorder 设置"))
		}
	})
	settingsGroup(c, i18n.T("托盘"))
	settingsCard(c, t, "apps", i18n.T("单击托盘图标"), i18n.T("打开快捷面板；右键打开菜单"), nil)
}

func (a *app) settingsShortcuts(c *ui.Context, t *ui.Theme) {
	settingsTitle(c, i18n.T("快捷键"))
	ui.Text(c, i18n.T("全局快捷键在任何程序里都有效。")).FontSize(13).TextColor(t.TextMuted).Margin(0, 0, 8, 0)
	for _, s := range []struct{ icon, label, key string }{
		{"screenshot", i18n.T("截图"), "Ctrl+I"},
		{"record", i18n.T("开始录制"), "Ctrl+R"},
		{"record_stop", i18n.T("停止录制"), "Ctrl+Shift+T"},
		{"scan_text", i18n.T("文字识别"), "Ctrl+B"},
		{"translate", i18n.T("框选翻译"), "Ctrl+T"},
		{"eyedropper", i18n.T("屏幕取色"), "Ctrl+Q"},
		{"apps", i18n.T("启动应用"), "Alt+Space"},
	} {
		desc := ""
		if err := shortcutErrors[s.key]; err != "" {
			desc = i18n.T("注册失败，可能已被其它程序占用：") + err
		}
		settingsCard(c.Key(s.key), t, s.icon, s.label, desc, func() { keyCaps(c, t, s.key) })
	}
	settingsGroup(c, i18n.T("录屏时"))
	for _, s := range []struct{ label, key string }{
		{i18n.T("暂停录制"), "F1"},
		{i18n.T("继续录制"), "F2"},
	} {
		settingsCard(c.Key("rec-"+s.key), t, "", s.label, "", func() { keyCaps(c, t, s.key) })
	}
	settingsGroup(c, i18n.T("截图时"))
	for _, s := range []struct{ label, key string }{
		{i18n.T("复制并关闭"), "Enter"},
		{i18n.T("钉在屏幕上"), "Ctrl+P"},
		{i18n.T("另存为…"), "Ctrl+S"},
		{i18n.T("撤销 / 重做"), "Ctrl+Z / Ctrl+Y"},
		{i18n.T("移动选区 / 调整大小"), "← ↑ → ↓ / Shift"},
		{i18n.T("取消"), "Esc"},
	} {
		settingsCard(c.Key("in-"+s.key), t, "", s.label, "", func() { keyCaps(c, t, s.key) })
	}
}

// keyCaps draws a shortcut as separate key caps.
func keyCaps(c *ui.Context, t *ui.Theme, combo string) {
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		for i, part := range strings.Split(combo, " / ") {
			if i > 0 {
				ui.Text(c, "/").FontSize(12).TextColor(t.TextMuted)
			}
			for _, key := range strings.Split(part, "+") {
				ui.Row(c).Height(26).Padding(0, 8).Radius(4).AlignItems(ui.Center).
					Background(t.Background).Border(1, t.Border).Children(func() {
					ui.Text(c, key).Font(latinFont).FontSize(12).SingleLine()
				})
			}
		}
	})
}

func (a *app) settingsShot(c *ui.Context, t *ui.Theme) {
	settingsTitle(c, i18n.T("截图"))
	p := a.prefs
	changed := false
	settingsCard(c, t, "save", i18n.T("自动保存文件"), i18n.T("复制的同时在截图文件夹里存一份 PNG"), func() {
		changed = settingsSwitch(c.Key("save-file"), &p.ShotSaveFile, i18n.T("自动保存文件")) || changed
	})
	settingsCard(c, t, "folder_open", i18n.T("截图文件夹"), shotDirLabel(), func() {
		if ui.Button(c.Key("open-shots"), i18n.T("打开")).Clicked() {
			a.openShotFolder()
		}
	})
	settingsGroup(c, i18n.T("默认值（截图工具条里的修改会记住）"))
	quality := int(p.ShotQuality)
	settingsCard(c, t, "image", i18n.T("图片质量"), i18n.T("低：长边压到 1280 px；中、高：按屏幕像素 1:1"), func() {
		changed = settingsSegmented(c.Key("quality"), &quality, i18n.T("图片质量"), i18n.T("低"), i18n.T("中"), i18n.T("高")) || changed
	})
	style := int(p.ShotStyle)
	settingsCard(c, t, "rectangle_landscape", i18n.T("样式"), i18n.T("卡片：圆角、投影和透明留白"), func() {
		changed = settingsSegmented(c.Key("style"), &style, i18n.T("样式"), i18n.T("原图"), i18n.T("浅色卡片"), i18n.T("深色卡片")) || changed
	})
	settingsCard(c, t, "copy", i18n.T("同时复制文件路径"), i18n.T("需要开启自动保存；WPS、Excel 会因此粘贴成路径"), func() {
		changed = settingsSwitch(c.Key("copy-path"), &p.ShotCopyPath, i18n.T("同时复制文件路径")) || changed
	})
	if changed || quality != int(p.ShotQuality) || style != int(p.ShotStyle) {
		p.ShotQuality, p.ShotStyle = shotQuality(quality), shotStyle(style)
		a.setPrefs(p)
	}
}

func shotDirLabel() string {
	dir, err := shotDir()
	if err != nil {
		return err.Error()
	}
	return dir
}

func (a *app) settingsRecord(c *ui.Context, t *ui.Theme) {
	settingsTitle(c, i18n.T("录屏"))
	p := a.prefs
	changed := false
	settingsCard(c, t, "folder_open", i18n.T("录屏文件夹"), videoDirLabel(), func() {
		if ui.Button(c.Key("open-videos"), i18n.T("打开")).Clicked() {
			a.openVideoFolder()
		}
	})
	settingsGroup(c, i18n.T("默认值（录屏工具条里的修改会记住）"))
	settingsCard(c, t, "speaker_2", i18n.T("系统声音"), "", func() {
		changed = settingsSwitch(c.Key("system-audio"), &p.RecordSystemAudio, i18n.T("系统声音")) || changed
	})
	settingsCard(c, t, "mic", i18n.T("麦克风"), "", func() {
		changed = settingsSwitch(c.Key("mic"), &p.RecordMicrophone, i18n.T("麦克风")) || changed
	})
	fps := 1
	if p.RecordFPS == 30 {
		fps = 0
	}
	settingsCard(c, t, "video_clip", i18n.T("帧率"), "", func() {
		changed = settingsSegmented(c.Key("fps"), &fps, i18n.T("帧率"), "30 fps", "60 fps") || changed
	})
	quality := int(p.RecordQuality)
	settingsCard(c, t, "image", i18n.T("画质"), i18n.T("画质越高文件越大"), func() {
		changed = settingsSegmented(c.Key("quality"), &quality, i18n.T("画质"), i18n.T("标准"), i18n.T("高清"), i18n.T("极清")) || changed
	})
	settingsGroup(c, i18n.T("高级"))
	encoding := int(p.RecordEncoding)
	settingsCard(c, t, "options", i18n.T("编码方式"), i18n.T("自动：能用硬件编码时使用硬件；硬件不支持当前参数时会自动改用软件"), func() {
		changed = settingsSegmented(c.Key("encoding"), &encoding, i18n.T("编码方式"), i18n.T("自动"), i18n.T("硬件"), i18n.T("软件")) || changed
	})
	gifDesc := i18n.T("录制不超过 12 秒时，同时导出 GIF")
	if !gifAvailable() {
		gifDesc = i18n.T("需要先安装 FFmpeg 并加入 PATH")
	}
	settingsCard(c, t, "image", i18n.T("同时导出 GIF"), gifDesc, func() {
		if gifAvailable() {
			changed = settingsSwitch(c.Key("gif"), &p.RecordGIF, i18n.T("同时导出 GIF")) || changed
		}
	})
	if changed {
		p.RecordFPS = []int{30, 60}[fps]
		p.RecordQuality = recording.Quality(quality)
		p.RecordEncoding = recording.EncodingMode(encoding)
		a.setPrefs(p)
	}
}

func videoDirLabel() string {
	dir, err := videoDir()
	if err != nil {
		return err.Error()
	}
	return dir
}

func (a *app) settingsTranslate(c *ui.Context, t *ui.Theme, w *settingsWindow) {
	settingsTitle(c, i18n.T("翻译"))
	status := i18n.T("未设置，首次翻译时会提示输入")
	label := i18n.T("设置 Key…")
	if w.hasKey {
		status, label = i18n.T("已设置，加密保存在本机"), i18n.T("更换 Key…")
	}
	settingsCard(c, t, "translate", "DeepSeek API Key", status, func() {
		if ui.Button(c.Key("key"), label).Clicked() {
			a.showKeyDialog(func() {
				if a.settings == w {
					w.refresh()
					w.window.Invalidate()
				}
			})
		}
	})
	settingsCard(c, t, "info", i18n.T("翻译方式"), i18n.T("框选的截图以 JPEG 发送给 DeepSeek 识别并翻译；Windows 自带 OCR 在本机定位文字。非母语内容译成界面语言，母语内容译成英语。"), nil)
}

func (a *app) settingsAbout(c *ui.Context, t *ui.Theme) {
	settingsTitle(c, i18n.T("关于"))
	settingsCard(c, t, "", "ClipRecorder", i18n.T("版本 ")+appVersion, func() {
		ui.Link(c.Key("site"), "GitHub", "https://github.com/soidaken/ClipRecorder")
	})
	settingsCard(c, t, "folder_open", i18n.T("日志与数据"), appDataDir(), func() {
		if ui.Button(c.Key("open-data"), i18n.T("打开")).Clicked() {
			if err := mygo.Shell.OpenPath(appDataDir()); err != nil {
				a.notify(i18n.T("打开文件夹失败"), err.Error())
			}
		}
	})
	settingsCard(c, t, "", i18n.T("第三方"), i18n.T("图标来自 Fluent UI System Icons（MIT）；文字识别使用 PP-OCR。"), nil)
}

func appDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	dir = filepath.Join(dir, "ClipRecorder")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}
