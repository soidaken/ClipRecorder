package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unsafe"

	"cliprecorder/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/mozillazg/go-pinyin"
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
	iconChecks      map[string]bool
	query           string
	launching       bool
	history         []launcherEntry
	message         string
	selectedSection int // 0: search results, 1: history, -1: nothing
	selectedIndex   int
	selectedQuery   string
	scrollSelection bool
}

// The tray process owns this cache. Workers publish changes on the UI thread.
type launcherCache struct {
	entries     []launcherEntry
	results     map[string][]launcherEntry
	history     []launcherEntry
	icons       map[string]launcherIconData
	iconOrder   []string
	iconPending map[string]bool
	refreshing  bool
	indexed     bool
}

type launcherIconData struct {
	bitmap *ui.Bitmap
	digest [sha256.Size]byte
}

func (cache *launcherCache) search(query string) []launcherEntry {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil
	}
	if results, ok := cache.results[query]; ok {
		return results
	}
	results := launcherResults(cache.entries, query)
	if len(cache.results) >= 64 || cache.results == nil {
		cache.results = make(map[string][]launcherEntry)
	}
	cache.results[query] = results
	return results
}

func (cache *launcherCache) setEntries(entries []launcherEntry) bool {
	if slices.EqualFunc(cache.entries, entries, func(a, b launcherEntry) bool {
		return a.Name == b.Name && a.Path == b.Path && a.ID == b.ID
	}) {
		return false
	}
	cache.entries = entries
	clear(cache.results)
	return true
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
			out = append(out, launcherEntry{Name: name, Path: path})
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
	l := &launcher{history: a.launcherCache.history}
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
			l.iconChecks = make(map[string]bool)
			l.window.Invalidate()
			a.refreshLauncherEntries()
		}
	})
	centerLauncher(l.window)
	l.window.ShowInactive()
	centerLauncher(l.window)
}

func (a *app) warmLauncher() {
	a.launcherCache.history = loadLauncherHistory()
	for _, item := range a.launcherCache.history {
		a.loadLauncherIcon(item.Path)
	}
	a.refreshLauncherEntries()
}

func (a *app) refreshLauncherEntries() {
	cache := &a.launcherCache
	if cache.refreshing {
		return
	}
	cache.refreshing = true
	cold := !cache.indexed
	previous := cache.entries
	go func() {
		apps, err := mygo.Shell.InstalledApps()
		if err != nil && !cold {
			mygo.RunOnMain(func() { cache.refreshing = false })
			return
		}
		indexes := make(map[string]launcherEntry, len(previous))
		for _, entry := range previous {
			indexes[entry.Name] = entry
		}
		reuseIndex := func(entry launcherEntry) launcherEntry {
			if old, ok := indexes[entry.Name]; ok {
				entry.searchPinyin, entry.pinyinPrefixes = old.searchPinyin, old.pinyinPrefixes
				return entry
			}
			return indexLauncherEntry(entry)
		}
		entries := make([]launcherEntry, 0, len(apps))
		names := map[string]bool{}
		for _, app := range apps {
			entries = append(entries, reuseIndex(launcherEntry{Name: app.Name, Path: app.Path, ID: app.ID}))
			names[strings.ToLower(app.Name)] = true
		}
		if cold && len(entries) > 0 {
			first := slices.Clone(entries)
			mygo.RunOnMain(func() {
				if cache.setEntries(first) && a.launcher != nil {
					a.launcher.window.Invalidate()
				}
			})
		}
		for _, entry := range collectLauncherEntries() {
			if !names[strings.ToLower(entry.Name)] {
				entries = append(entries, reuseIndex(entry))
				names[strings.ToLower(entry.Name)] = true
			}
		}
		mygo.RunOnMain(func() {
			cache.refreshing = false
			cache.indexed = true
			changed := cache.setEntries(entries)
			if (cold || changed) && a.launcher != nil {
				a.launcher.window.Invalidate()
			}
		})
	}()
}

func centerLauncher(w *mygo.Window) {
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
		return
	}
	work := image.Rect(int(info.Work.Left), int(info.Work.Top), int(info.Work.Right), int(info.Work.Bottom))
	center := work.Min.Add(work.Size().Div(2))
	for i := 0; i < 2; i++ {
		scale := windowScale(w)
		ww, hh := int(launcherWidth*scale), int(launcherHeight*scale)
		ww = min(ww, work.Dx())
		hh = min(hh, work.Dy())
		area := image.Rect(center.X-ww/2, center.Y-hh/2, center.X-ww/2+ww, center.Y-hh/2+hh)
		placePhysical(w, area)
	}
}

var (
	launcherAccent   = ui.RGB(94, 184, 230)
	launcherMuted    = ui.RGB(133, 152, 168)
	launcherHairline = ui.RGBA(220, 235, 245, 0.09)
)

func (a *app) launcherView(c *ui.Context, l *launcher) {
	toolTheme(c)
	if c.Shortcut(0, ui.KeyEscape) {
		l.window.Close()
		return
	}
	panel := ui.Column(c).Fill()
	panel.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, ui.RGBA(16, 23, 32, 0.97), 20)
		p.Stroke(ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}, ui.RGBA(220, 235, 245, 0.18), 19.5, 1)
	})
	panel.Children(func() {
		// Header: a borderless, oversized search line like a command palette.
		var input ui.Element
		ui.Row(c).Height(64).FillWidth().Padding(0, 24).Gap(14).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Icon(c, launcherSearchIcon).FontSize(22).TextColor(launcherAccent).Shrink(0)
			input = ui.TextInputBase(c, &l.query).Placeholder(i18n.T("搜索应用名称或 EXE 文件名")).AutoFocus().FocusRing(false).Font(uiFont).FontSize(18).TextColor(ink).MinWidth(0).Height(44).Grow(1)
			composing := input.Composing()
			input.OnTextKey(func(ev ui.TextKey) bool {
				if composing {
					switch ev.Key {
					case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
						return true
					}
					return false
				}
				if ev.Key == ui.KeyEnter && ev.Mods == ui.Ctrl|ui.Shift {
					current := a.launcherCache.search(l.query)
					l.syncSelection(current)
					if selected, ok := l.selectedEntry(current); ok {
						a.launchEntry(l, selected, true)
					}
					return true
				}
				if ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
					current := a.launcherCache.search(l.query)
					l.syncSelection(current)
					l.moveSelection(ev.Key, current)
					return true
				}
				return false
			})
		})
		launcherDivider(c)
		// An input event can change the query while building the input.
		results := a.launcherCache.search(l.query)
		l.syncSelection(results)
		if input.Submitted() {
			if selected, ok := l.selectedEntry(results); ok {
				a.launchEntry(l, selected, false)
				return
			}
		}
		ui.Scroll(c).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Padding(14, 18, 14, 18).Gap(8).Children(func() {
				if l.message != "" {
					ui.Text(c, l.message).FontSize(12).TextColor(ui.RGB(255, 160, 160)).Padding(0, 6)
				}
				if strings.TrimSpace(l.query) != "" {
					launcherSection(c, i18n.T("搜索结果"), len(results))
					if len(results) == 0 {
						if !a.launcherCache.indexed {
							launcherEmpty(c, i18n.T("正在查找应用…"))
						} else {
							launcherEmpty(c, i18n.T("没有找到匹配的应用"))
						}
					} else {
						a.launcherGrid(c, l, results, 0)
					}
					ui.Column(c).FillWidth().Height(8)
				}
				launcherSection(c, i18n.T("最近启动"), len(l.history))
				if len(l.history) == 0 {
					launcherEmpty(c, i18n.T("启动过的应用会显示在这里"))
				} else {
					a.launcherGrid(c, l, l.history, 1)
				}
			})
		})
		launcherDivider(c)
		// Footer: keycaps instead of a sentence.
		ui.Row(c).Height(40).FillWidth().Padding(0, 22).Gap(18).AlignItems(ui.Center).Justify(ui.End).Shrink(0).Children(func() {
			launcherHint(c, "↑ ↓ ← →", i18n.T("选择"))
			launcherHint(c, "Enter", i18n.T("启动"))
			launcherHint(c, "Ctrl+Shift+Enter", i18n.T("以管理员身份运行"))
			launcherHint(c, "Esc", i18n.T("关闭"))
		})
	})
}

func launcherDivider(c *ui.Context) {
	ui.Column(c).FillWidth().Height(1).Shrink(0).Background(launcherHairline)
}

// launcherSection is a section header: muted title with an item count.
func launcherSection(c *ui.Context, title string, count int) {
	ui.Row(c).FillWidth().Padding(0, 6).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(launcherMuted)
		if count > 0 {
			ui.Text(c, fmt.Sprint(count)).FontSize(10).FontWeight(600).TextColor(launcherMuted).Padding(1, 6).Radius(8).Background(ui.RGBA(255, 255, 255, 0.06))
		}
	})
}

// launcherEmpty is a placeholder for a section with nothing to show.
func launcherEmpty(c *ui.Context, text string) {
	ui.Column(c).FillWidth().Height(76).Radius(12).Justify(ui.Center).AlignItems(ui.Center).Border(1, launcherHairline).Background(ui.RGBA(255, 255, 255, 0.025)).Children(func() {
		ui.Text(c, text).FontSize(12).TextColor(launcherMuted)
	})
}

func launcherHint(c *ui.Context, key, label string) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, key).FontSize(10).FontWeight(600).TextColor(ui.RGB(190, 206, 218)).Padding(2, 6).Radius(5).Background(ui.RGBA(255, 255, 255, 0.07)).Border(1, ui.RGBA(255, 255, 255, 0.10))
		ui.Text(c, label).FontSize(11).TextColor(launcherMuted)
	})
}

func (a *app) launcherGrid(c *ui.Context, l *launcher, items []launcherEntry, section int) {
	ui.Grid(c).Columns(5).Gap(6).FillWidth().Children(func() {
		for i, item := range items {
			item := item
			selected := l.selectedSection == section && l.selectedIndex == i
			b := ui.ButtonBase(c.Key(item.Path)).Height(102).Radius(12).Cursor(ui.CursorPointer).Description(item.Name)
			// Tiles are flat until hovered or selected, so icons carry the grid.
			switch {
			case selected:
				b.Background(ui.RGBA(94, 184, 230, 0.20)).Border(1, ui.RGBA(120, 200, 240, 0.70))
			case b.Hovered():
				b.Background(ui.RGBA(255, 255, 255, 0.06)).Border(1, ui.RGBA(255, 255, 255, 0.08))
			default:
				b.Border(1, ui.RGBA(255, 255, 255, 0))
			}
			if b.Pressed() {
				b.Background(ui.RGBA(94, 184, 230, 0.30))
			}
			if selected && l.scrollSelection {
				b.ScrollIntoView()
				l.scrollSelection = false
			}
			b.Children(func() {
				ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Gap(8).Padding(0, 6).Children(func() {
					if l.iconChecks != nil && !l.iconChecks[item.Path] {
						l.iconChecks[item.Path] = true
						a.loadLauncherIcon(item.Path)
					}
					if icon := a.launcherCache.icons[item.Path].bitmap; icon != nil {
						ui.Image(c, icon).Size(44, 44)
					} else {
						ui.Column(c).Size(44, 44).Radius(10).Background(ui.RGB(52, 70, 86)).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
							ui.Text(c, launcherInitial(item.Name)).FontSize(18).FontWeight(600).TextColor(ink)
						})
					}
					name := ui.Text(c, item.Name).Width(90).Height(30).FontSize(11).TextAlign(ui.Center).MaxLines(2).Ellipsis("…")
					if selected {
						name.TextColor(ink)
					} else {
						name.TextColor(ui.RGB(196, 210, 221))
					}
				})
			})
			ui.TooltipBase(c, b, func(tip ui.Element) {
				tip.MaxWidth(360).Padding(6, 10).Radius(7).Background(ui.RGB(35, 43, 52)).Border(1, ui.RGBA(255, 255, 255, 0.2)).Children(func() {
					ui.Text(c, item.Name).FontSize(12).TextColor(ink)
				})
			})
			if b.Clicked() {
				a.launchEntry(l, item, false)
			}
		}
	})
}

// launcherInitial is the placeholder glyph shown until an app icon loads.
func launcherInitial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return strings.ToUpper(string(r))
	}
	return "?"
}

func (a *app) loadLauncherIcon(path string) {
	cache := &a.launcherCache
	if cache.iconPending[path] {
		return
	}
	if cache.iconPending == nil {
		cache.iconPending = make(map[string]bool)
	}
	cache.iconPending[path] = true
	previous := cache.icons[path]
	go func() {
		icon := checkLauncherIcon(path, previous)
		mygo.RunOnMain(func() {
			delete(cache.iconPending, path)
			if icon.bitmap == previous.bitmap {
				return
			}
			if cache.icons == nil {
				cache.icons = make(map[string]launcherIconData)
			}
			if _, exists := cache.icons[path]; !exists {
				if len(cache.iconOrder) == 256 {
					delete(cache.icons, cache.iconOrder[0])
					cache.iconOrder = cache.iconOrder[1:]
				}
				cache.iconOrder = append(cache.iconOrder, path)
			}
			cache.icons[path] = icon
			if a.launcher != nil {
				a.launcher.window.Invalidate()
			}
			if a.switcher != nil {
				a.switcher.window.Invalidate()
			}
		})
	}()
}
func (a *app) launchEntry(l *launcher, item launcherEntry, asAdmin bool) {
	if l.launching {
		return
	}
	l.launching = true
	l.message = ""
	go func() {
		err := launchThroughExplorer(item.Path, asAdmin)
		mygo.RunOnMain(func() {
			l.launching = false
			if err != nil {
				if a.launcher == l {
					l.message = "启动失败：" + err.Error()
					l.window.Invalidate()
				}
				return
			}
			a.launcherCache.history = recentLauncherEntry(a.launcherCache.history, item)
			_ = saveLauncherHistory(a.launcherCache.history)
			if a.launcher == l {
				l.window.Close()
			}
		})
	}()
}

// Use the same icon that Windows Explorer shows, including packaged apps.
func checkLauncherIcon(path string, previous launcherIconData) launcherIconData {
	data, err := mygo.Shell.FileIcon(path, 48)
	if err != nil {
		return previous
	}
	digest := sha256.Sum256(data)
	if previous.bitmap != nil && digest == previous.digest {
		return previous
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return previous
	}
	return launcherIconData{bitmap: ui.NewBitmap(img), digest: digest}
}
