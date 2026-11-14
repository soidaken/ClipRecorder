package main

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"

	"cliprecorder/internal/capture"
	"cliprecorder/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/mozillazg/go-pinyin"
	"golang.org/x/sys/windows"
)

type launcherEntry struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	ID             string `json:"id,omitempty"`
	searchPinyin   []string
	pinyinPrefixes []string
}
type launcher struct {
	window          *mygo.Window
	backdrop        *ui.Bitmap
	query           string
	entries         []launcherEntry
	history         []launcherEntry
	icons           map[string]*ui.Bitmap
	iconPending     map[string]bool
	loading         bool
	message         string
	selectedSection int // 0: search results, 1: history, -1: nothing
	selectedIndex   int
	selectedQuery   string
	scrollSelection bool
}

const launcherWidth, launcherHeight = 600, 490

var launcherSearchIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5"/><path d="m15.5 15.5 4.5 4.5"/></svg>`))

func launcherHistoryPath() string {
	root, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "ClipRecorder", "launcher-history.json")
}
func loadLauncherHistory() []launcherEntry {
	data, err := os.ReadFile(launcherHistoryPath())
	if err != nil {
		return nil
	}
	var items []launcherEntry
	if json.Unmarshal(data, &items) != nil {
		return nil
	}
	var out []launcherEntry
	for _, item := range items {
		if item.Name != "" && item.Path != "" {
			if item.ID != "" {
				out = append(out, item)
			} else if _, err := os.Stat(item.Path); err == nil {
				out = append(out, item)
			}
		}
		if len(out) == 10 {
			break
		}
	}
	return out
}
func saveLauncherHistory(items []launcherEntry) error {
	path := launcherHistoryPath()
	if path == "" {
		return os.ErrNotExist
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "launcher-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
func recentLauncherEntry(items []launcherEntry, item launcherEntry) []launcherEntry {
	out := []launcherEntry{item}
	for _, v := range items {
		if !strings.EqualFold(v.Path, item.Path) {
			out = append(out, v)
			if len(out) == 10 {
				break
			}
		}
	}
	return out
}
func launcherMatches(name, query string) bool {
	name = strings.ToLower(name)
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	if strings.Contains(name, query) {
		return true
	}
	r := []rune(query)
	i := 0
	for _, c := range name {
		if c == r[i] {
			i++
			if i == len(r) {
				return true
			}
		}
	}
	return false
}

// Cache both full pinyin and initials when indexing; retain ordinary letters.
func launcherPinyin(name string) ([]string, []string) {
	args := pinyin.NewArgs()
	args.Heteronym = true
	args.Fallback = func(r rune, _ pinyin.Args) []string { return []string{string(r)} }
	variants, initials := []string{""}, []string{""}
	var prefixes []string
	for _, choices := range pinyin.Pinyin(name, args) {
		var next, short []string
		for _, v := range variants {
			for _, choice := range choices {
				if len(next) < 32 {
					next = append(next, v+choice)
				}
			}
		}
		for _, v := range initials {
			for _, choice := range choices {
				if len(short) < 32 && choice != "" {
					short = append(short, v+string([]rune(choice)[0]))
				}
			}
		}
		variants, initials = next, short
		prefixes = append(prefixes, next...)
	}
	return append(variants, initials...), prefixes
}

func indexLauncherEntry(e launcherEntry) launcherEntry {
	e.searchPinyin, e.pinyinPrefixes = launcherPinyin(e.Name)
	return e
}
func launcherResults(entries []launcherEntry, q string) []launcherEntry {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	type match struct {
		entry launcherEntry
		rank  int
	}
	var found []match
	for _, e := range entries {
		name := strings.ToLower(e.Name)
		pinyinMatch := false
		pinyinExactPrefix := false
		for _, v := range e.pinyinPrefixes {
			if strings.EqualFold(v, q) {
				pinyinExactPrefix = true
				break
			}
		}
		for _, v := range e.searchPinyin {
			if strings.Contains(strings.ToLower(v), q) {
				pinyinMatch = true
				break
			}
		}
		rank := -1
		switch {
		case strings.HasPrefix(name, q):
			rank = 0
		case strings.Contains(name, q):
			rank = 1
		case pinyinExactPrefix:
			rank = 1
		case strings.Contains(strings.ToLower(filepath.Base(e.Path)), q), strings.Contains(strings.ToLower(e.ID), q):
			rank = 2
		case pinyinMatch:
			rank = 2
		case launcherMatches(name, q):
			rank = 3
		}
		if rank >= 0 {
			found = append(found, match{e, rank})
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].rank < found[j].rank })
	out := make([]launcherEntry, 0, min(len(found), 10))
	for _, m := range found {
		out = append(out, m.entry)
		if len(out) == 10 {
			break
		}
	}
	return out
}

// Keep the default selection on the first search match when the query changes.
func (l *launcher) syncSelection(results []launcherEntry) {
	if l.selectedQuery != l.query {
		l.selectedQuery, l.selectedSection, l.selectedIndex = l.query, 0, 0
	}
	if l.selectedSection == 0 && len(results) == 0 {
		l.selectedSection, l.selectedIndex = -1, 0
		if strings.TrimSpace(l.query) == "" && len(l.history) > 0 {
			l.selectedSection = 1
		}
	} else if l.selectedSection == 1 && len(l.history) == 0 {
		l.selectedSection, l.selectedIndex = -1, 0
		if len(results) > 0 {
			l.selectedSection = 0
		}
	} else if l.selectedSection == -1 && len(results) > 0 {
		l.selectedSection, l.selectedIndex = 0, 0
	}
	if l.selectedSection == 0 && len(results) > 0 {
		l.selectedIndex = min(l.selectedIndex, len(results)-1)
	}
	if l.selectedSection == 1 && len(l.history) > 0 {
		l.selectedIndex = min(l.selectedIndex, len(l.history)-1)
	}
}

func (l *launcher) moveSelection(key ui.Key, results []launcherEntry) {
	counts := [2]int{len(results), len(l.history)}
	section, index := l.selectedSection, l.selectedIndex
	if section < 0 {
		if counts[0] > 0 {
			section = 0
		} else if counts[1] > 0 {
			section = 1
		} else {
			return
		}
		index = 0
	} else {
		switch key {
		case ui.KeyLeft:
			if index%5 > 0 {
				index--
			}
		case ui.KeyRight:
			if index%5 < 4 && index+1 < counts[section] {
				index++
			}
		case ui.KeyUp:
			if index >= 5 {
				index -= 5
			} else if section == 1 && counts[0] > 0 {
				section = 0
				index = min(((counts[0]-1)/5)*5+index, counts[0]-1)
			}
		case ui.KeyDown:
			if index+5 < counts[section] {
				index += 5
			} else if section == 0 && counts[1] > 0 {
				section = 1
				index = min(index%5, counts[1]-1)
			}
		}
	}
	if section != l.selectedSection || index != l.selectedIndex {
		l.selectedSection, l.selectedIndex, l.scrollSelection = section, index, true
	}
}

func (l *launcher) selectedEntry(results []launcherEntry) (launcherEntry, bool) {
	if l.selectedSection == 0 && l.selectedIndex >= 0 && l.selectedIndex < len(results) {
		return results[l.selectedIndex], true
	}
	if l.selectedSection == 1 && l.selectedIndex >= 0 && l.selectedIndex < len(l.history) {
		return l.history[l.selectedIndex], true
	}
	return launcherEntry{}, false
}
func collectLauncherEntries() []launcherEntry {
	var out []launcherEntry
	seen := map[string]bool{}
	add := func(path string) {
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".lnk" && ext != ".exe" {
			return
		}
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if name == "" {
			return
		}
		key := strings.ToLower(path)
		if !seen[key] {
			seen[key] = true
			out = append(out, indexLauncherEntry(launcherEntry{Name: name, Path: path}))
		}
	}
	roots := []string{filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`), filepath.Join(os.Getenv("PROGRAMDATA"), `Microsoft\Windows\Start Menu\Programs`), filepath.Join(os.Getenv("USERPROFILE"), "Desktop"), filepath.Join(os.Getenv("PUBLIC"), "Desktop")}
	walk := func(root string, maxDepth int) {
		if root == "" {
			return
		}
		filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				rel, e := filepath.Rel(root, path)
				if e != nil {
					return filepath.SkipDir
				}
				if rel != "." && len(strings.Split(rel, string(filepath.Separator))) > maxDepth {
					return filepath.SkipDir
				}
				return nil
			}
			add(path)
			return nil
		})
	}
	for _, root := range roots {
		walk(root, 8)
	}
	// Include ordinary installations that have no Start menu shortcut.
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")} {
		walk(root, 5)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}
func (a *app) beginLauncher() {
	if a.launcher != nil {
		a.launcher.window.Focus()
		return
	}
	l := &launcher{history: loadLauncherHistory(), icons: map[string]*ui.Bitmap{}, iconPending: map[string]bool{}, loading: true}
	a.launcher = l
	l.window = mygo.NewFlyout(mygo.FlyoutOptions{Tray: a.tray, Focusable: true, Width: launcherWidth, Height: launcherHeight, Hidden: true, Content: ui.View(func(c *ui.Context) { a.launcherView(c, l) })})
	disableWindowAnimation(l.window)
	l.window.OnClosed(func() {
		if a.launcher == l {
			a.launcher = nil
		}
	})
	// Native UI may paint its first frame only after the window is shown.
	// Keep that first frame invisible so the compositor never exposes its
	// initial white surface, then reveal the finished panel and focus it.
	l.window.SetOpacity(0)
	l.window.OnReadyToShow(func() {
		if a.launcher == l {
			l.window.SetOpacity(1)
			l.window.Focus()
		}
	})
	// Sample the desktop before showing the flyout, so the backdrop never
	// captures the launcher itself. Re-sample whenever the launcher opens.
	if area := centerLauncher(l.window); !area.Empty() {
		if screen, err := capture.Snapshot(area); err == nil {
			l.backdrop = ui.NewBitmap(blurRGBA(screen, 18*windowScale(l.window)))
		}
	}
	l.window.ShowInactive()
	centerLauncher(l.window)
	go func() {
		apps, _ := mygo.Shell.InstalledApps()
		entries := make([]launcherEntry, 0, len(apps))
		names := map[string]bool{}
		for _, app := range apps {
			entries = append(entries, indexLauncherEntry(launcherEntry{Name: app.Name, Path: app.Path, ID: app.ID}))
			names[strings.ToLower(app.Name)] = true
		}
		first := append([]launcherEntry(nil), entries...)
		mygo.RunOnMain(func() {
			if a.launcher == l {
				l.entries = first
				l.loading = false
				l.window.Invalidate()
			}
		})
		for _, entry := range collectLauncherEntries() {
			if !names[strings.ToLower(entry.Name)] {
				entries = append(entries, entry)
				names[strings.ToLower(entry.Name)] = true
			}
		}
		mygo.RunOnMain(func() {
			if a.launcher == l {
				l.entries = entries
				l.window.Invalidate()
			}
		})
	}()
}
func centerLauncher(w *mygo.Window) image.Rectangle {
	var pt struct{ X, Y int32 }
	pickerCursor.Call(uintptr(unsafe.Pointer(&pt)))
	mon, _, _ := user32.NewProc("MonitorFromPoint").Call(uintptr(uint64(uint32(pt.X))|uint64(uint32(pt.Y))<<32), 2)
	var info struct {
		Size          uint32
		Monitor, Work nativeRect
		Flags         uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return image.Rectangle{}
	}
	work := image.Rect(int(info.Work.Left), int(info.Work.Top), int(info.Work.Right), int(info.Work.Bottom))
	center := work.Min.Add(work.Size().Div(2))
	var area image.Rectangle
	for i := 0; i < 2; i++ {
		scale := windowScale(w)
		ww, hh := int(launcherWidth*scale), int(launcherHeight*scale)
		ww = min(ww, work.Dx())
		hh = min(hh, work.Dy())
		area = image.Rect(center.X-ww/2, center.Y-hh/2, center.X-ww/2+ww, center.Y-hh/2+hh)
		placePhysical(w, area)
	}
	return area
}
func (a *app) launcherView(c *ui.Context, l *launcher) {
	toolTheme(c)
	if c.Shortcut(0, ui.KeyEscape) {
		l.window.Close()
		return
	}
	results := launcherResults(l.entries, l.query)
	l.syncSelection(results)
	panel := ui.Column(c).Fill().Padding(18, 20).Gap(12)
	panel.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Clip(r, 22, func() {
			if l.backdrop != nil {
				p.Image(l.backdrop, r, ui.FillBox)
				p.Fill(r, ui.RGBA(12, 20, 30, 0.67), 22)
			} else {
				p.Fill(r, ui.RGB(22, 30, 40), 22)
			}
		})
		p.Stroke(ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}, ui.RGBA(220, 235, 245, 0.22), 21.5, 1)
	})
	panel.Children(func() {
		var input ui.Element
		search := ui.Row(c).Height(56).FillWidth().Padding(0, 17).Gap(13).AlignItems(ui.Center)
		search.Draw(func(p *ui.Painter, r ui.Rect) {
			// Draw the complete silhouette as a rounded vector, including the
			// outline, rather than clipping a rectangular text-input background.
			p.Fill(r, ui.RGBA(20, 28, 38, 0.97), 16)
			p.Stroke(ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}, ui.RGBA(170, 208, 230, 0.52), 15.5, 1)
		})
		search.Children(func() {
			ui.Icon(c, launcherSearchIcon).FontSize(20).TextColor(ui.RGB(155, 205, 228)).Shrink(0)
			input = ui.TextInputBase(c, &l.query).Placeholder(i18n.T("搜索应用名称或 EXE 文件名")).AutoFocus().FocusRing(false).Font(uiFont).FontSize(15).TextColor(ink).MinWidth(0).Height(42).Grow(1)
			composing := input.Composing()
			input.OnTextKey(func(ev ui.TextKey) bool {
				if composing {
					switch ev.Key {
					case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
						return true
					}
					return false
				}
				if ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
					current := launcherResults(l.entries, l.query)
					l.syncSelection(current)
					l.moveSelection(ev.Key, current)
					return true
				}
				return false
			})
			ui.Text(c, "ESC").FontSize(10).FontWeight(600).TextColor(ui.RGB(169, 188, 203)).Padding(4, 7).Radius(6).Background(ui.RGBA(255, 255, 255, 0.07)).Border(1, ui.RGBA(255, 255, 255, 0.10))
		})
		// An input event can change the query while building the input.
		results = launcherResults(l.entries, l.query)
		l.syncSelection(results)
		if input.Submitted() {
			if selected, ok := l.selectedEntry(results); ok {
				a.launchEntry(l, selected)
				return
			}
		}
		ui.Scroll(c).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(10).Children(func() {
				if l.message != "" {
					ui.Text(c, l.message).FontSize(12).TextColor(ui.RGB(255, 160, 160))
				}
				if strings.TrimSpace(l.query) != "" {
					launcherLabel(c, i18n.T("搜索结果"))
					if len(results) == 0 {
						if l.loading {
							launcherLabel(c, i18n.T("正在查找应用…"))
						} else {
							launcherLabel(c, i18n.T("没有找到匹配的应用"))
						}
					} else {
						a.launcherGrid(c, l, results, 0)
					}
				}
				launcherLabel(c, i18n.T("最近启动"))
				if len(l.history) == 0 {
					launcherLabel(c, i18n.T("启动过的应用会显示在这里"))
				} else {
					a.launcherGrid(c, l, l.history, 1)
				}
			})
		})
		launcherLabel(c, i18n.T("方向键选择 · Enter 启动 · Esc 关闭"))
	})
}

func launcherLabel(c *ui.Context, text string) {
	ui.Text(c, text).AlignSelf(ui.Start).FontSize(11).FontWeight(600).TextColor(ui.RGB(203, 220, 231)).Padding(5, 10).Radius(8).Background(ui.RGBA(20, 29, 38, 0.95)).Border(1, ui.RGBA(196, 221, 234, 0.10))
}

func (a *app) launcherGrid(c *ui.Context, l *launcher, items []launcherEntry, section int) {
	ui.Grid(c).Columns(5).Gap(8).FillWidth().Children(func() {
		for i, item := range items {
			item := item
			b := ui.ButtonBase(c.Key(item.Path)).Height(112).Radius(14).Cursor(ui.CursorPointer).Description(item.Name)
			top, bottom := ui.RGBA(38, 50, 62, 0.97), ui.RGBA(23, 32, 42, 0.97)
			edge := ui.RGBA(190, 220, 234, 0.13)
			if l.selectedSection == section && l.selectedIndex == i {
				top, bottom = ui.RGBA(67, 119, 147, 0.98), ui.RGBA(38, 75, 99, 0.98)
				edge = ui.RGBA(160, 218, 238, 0.68)
			} else if b.Hovered() {
				top, bottom = ui.RGBA(54, 73, 87, 0.98), ui.RGBA(32, 47, 60, 0.98)
				edge = ui.RGBA(160, 208, 230, 0.36)
			}
			if b.Pressed() {
				top, bottom = bottom, top
			}
			b.Gradient(top, bottom, 180).Border(1, edge).InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, 0.08))
			if l.selectedSection == section && l.selectedIndex == i && l.scrollSelection {
				b.ScrollIntoView()
				l.scrollSelection = false
			}
			b.Children(func() {
				ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Gap(7).Children(func() {
					if icon := l.icons[item.Path]; icon != nil {
						ui.Image(c, icon).Size(42, 42)
					} else {
						ui.Column(c).Size(72, 42).Radius(9).Background(ui.RGB(63, 83, 99)).Justify(ui.Center).Children(func() { ui.Text(c, item.Name).FontSize(9).FillWidth().MaxLines(2).TextColor(ink).TextAlign(ui.Center) })
						a.loadLauncherIcon(l, item)
					}
					ui.Text(c, item.Name).Width(92).Height(30).FontSize(11).TextColor(ink).TextAlign(ui.Center).MaxLines(2).Ellipsis("…")
				})
			})
			ui.TooltipBase(c, b, func(tip ui.Element) {
				tip.MaxWidth(360).Padding(6, 10).Radius(7).Background(ui.RGB(35, 43, 52)).Border(1, ui.RGBA(255, 255, 255, 0.2)).Children(func() {
					ui.Text(c, item.Name).FontSize(12).TextColor(ink)
				})
			})
			if b.Clicked() {
				a.launchEntry(l, item)
			}
		}
	})
}
func (a *app) loadLauncherIcon(l *launcher, item launcherEntry) {
	if l.iconPending[item.Path] {
		return
	}
	l.iconPending[item.Path] = true
	go func() {
		img := launcherIcon(item.Path)
		mygo.RunOnMain(func() {
			if a.launcher != l {
				return
			}
			if img != nil {
				l.icons[item.Path] = ui.NewBitmap(img)
			}
			l.window.Invalidate()
		})
	}()
}
func (a *app) launchEntry(l *launcher, item launcherEntry) {
	var err error
	if item.ID != "" {
		err = mygo.Shell.LaunchApp(mygo.InstalledApp{Name: item.Name, Path: item.Path, ID: item.ID})
	} else {
		var path, dir *uint16
		path, err = windows.UTF16PtrFromString(item.Path)
		if err == nil {
			dir, err = windows.UTF16PtrFromString(filepath.Dir(item.Path))
			if err == nil {
				err = windows.ShellExecute(0, nil, path, nil, dir, 1)
			}
		}
	}
	if err != nil {
		l.message = "启动失败：" + err.Error()
		l.window.Invalidate()
		return
	}
	l.history = recentLauncherEntry(l.history, item)
	_ = saveLauncherHistory(l.history)
	l.window.Close()
}

// Use the same icon that Windows Explorer shows, including packaged apps.
func launcherIcon(path string) image.Image {
	data, err := mygo.Shell.FileIcon(path, 48)
	if err != nil {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}
