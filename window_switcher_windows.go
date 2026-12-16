package main

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"cliprecorder/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

var (
	switchVisible    = user32.NewProc("IsWindowVisible")
	switchTitle      = user32.NewProc("GetWindowTextW")
	switchFlags      = user32.NewProc("GetWindowLongW")
	switchClass      = user32.NewProc("GetClassNameW")
	switchForeground = user32.NewProc("GetForegroundWindow")
	switchActivate   = user32.NewProc("SetForegroundWindow")
	switchAttach     = user32.NewProc("AttachThreadInput")
	switchMinimized  = user32.NewProc("IsIconic")
	switchRestore    = user32.NewProc("ShowWindowAsync")
	switchMonitor    = user32.NewProc("MonitorFromWindow")
)

type switchWindow struct {
	handle      uintptr
	pid         uint32
	title, path string
}

type windowSwitcher struct {
	columns     int
	cardHeight  float32
	gap         float32
	origin      uintptr
	app         *app
	altTab      bool
	window      *mygo.Window
	selected    uintptr
	items       []switchWindow
	previews    map[uintptr]*ui.Bitmap
	previewDone chan struct{}
}

// Each opening gets its own cards and geometry. Background scans only
// replace the cache for the next opening, never this session's snapshot.
func (a *app) newWindowSwitchSession(items []switchWindow, foreground uintptr, step int, scale float64) *windowSwitcher {
	width := float32(float64(a.switcherBounds.Dx()) / scale)
	height := float32(float64(a.switcherBounds.Dy()) / scale)
	columns, cardHeight, gap := switchGridLayout(len(items), width*0.76, height*0.76)
	s := &windowSwitcher{
		window: a.switcherOverlay, app: a, items: slices.Clone(items),
		origin: foreground, altTab: step != 0, columns: columns, cardHeight: cardHeight, gap: gap,
	}
	s.selected = stepSwitchWindow(s.items, foreground, step)
	if step == 1 && foreground == a.switchCurrent && slices.ContainsFunc(s.items, func(item switchWindow) bool {
		return item.handle == a.switchPrevious
	}) {
		s.selected = a.switchPrevious
	}
	return s
}

type switchWindowScan struct {
	items      []switchWindow
	paths      map[uint32]string
	title      [2048]uint16
	foreground uintptr
}

var switchWindowCallback = syscall.NewCallback(func(hwnd uintptr, data unsafe.Pointer) uintptr {
	(*switchWindowScan)(data).add(hwnd)
	return 1
})

// Respect window visibility and the current desktop, including minimized
// windows whose visible style might be changing during a focus transition.
func switchWindowPID(hwnd uintptr) uint32 {
	visible, _, _ := switchVisible.Call(hwnd)
	if visible == 0 {
		if minimized, _, _ := switchMinimized.Call(hwnd); minimized == 0 {
			return 0
		}
	}
	var cloaked uint32
	if windows.DwmGetWindowAttribute(windows.HWND(hwnd), 14, unsafe.Pointer(&cloaked), 4) == nil && cloaked != 0 {
		return 0
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err != nil || pid == uint32(os.Getpid()) {
		return 0
	}
	return pid
}

func (scan *switchWindowScan) add(hwnd uintptr) {
	pid := switchWindowPID(hwnd)
	if pid == 0 {
		return
	}
	const exStyle, toolWindow, appWindow, noActivate = 0xffffffec, 0x80, 0x40000, 0x08000000
	flags, _, _ := switchFlags.Call(hwnd, exStyle)
	if hwnd != scan.foreground && flags&appWindow == 0 && flags&(toolWindow|noActivate) != 0 {
		return
	}
	var class [128]uint16
	switchClass.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	switch windows.UTF16ToString(class[:]) {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "MultitaskingViewFrame":
		return
	}

	n, _, _ := switchTitle.Call(hwnd, uintptr(unsafe.Pointer(&scan.title[0])), uintptr(len(scan.title)))
	name := strings.TrimSpace(windows.UTF16ToString(scan.title[:n]))
	if name == "" && hwnd != scan.foreground && flags&appWindow == 0 {
		const style, caption = 0xfffffff0, 0x00c00000
		windowStyle, _, _ := switchFlags.Call(hwnd, style)
		if windowStyle&caption != caption {
			return
		}
	}
	path, known := scan.paths[pid]
	if !known {
		if process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err == nil {
			var filename [32768]uint16
			size := uint32(len(filename))
			if windows.QueryFullProcessImageName(process, 0, &filename[0], &size) == nil {
				path = windows.UTF16ToString(filename[:size])
			}
			windows.CloseHandle(process)
		}
		scan.paths[pid] = path
	}
	if name == "" {
		if path == "" {
			return
		}
		name = filepath.Base(path)
	}
	scan.items = append(scan.items, switchWindow{handle: hwnd, pid: pid, title: name, path: path})
}

func scanSwitchWindows(foreground uintptr) ([]switchWindow, error) {
	scan := switchWindowScan{paths: make(map[uint32]string), foreground: foreground}
	err := windows.EnumWindows(switchWindowCallback, unsafe.Pointer(&scan))
	if len(scan.items) == 0 && foreground != 0 {
		scan.add(foreground)
	}
	return scan.items, err
}

// EnumWindows follows stacking order. Keep survivors in their existing
// positions relative to one another, and append newly discovered windows.
func retainSwitchWindowOrder(previous, fresh []switchWindow) []switchWindow {
	type identity struct {
		handle uintptr
		pid    uint32
	}
	key := func(item switchWindow) identity { return identity{item.handle, item.pid} }
	byID := make(map[identity]switchWindow, len(fresh))
	for _, item := range fresh {
		byID[key(item)] = item
	}
	ordered := make([]switchWindow, 0, len(fresh))
	for _, item := range previous {
		id := key(item)
		if latest, ok := byID[id]; ok {
			ordered = append(ordered, latest)
			delete(byID, id)
		}
	}
	for _, item := range fresh {
		id := key(item)
		if _, ok := byID[id]; ok {
			ordered = append(ordered, item)
			delete(byID, id)
		}
	}
	return ordered
}

func (a *app) observeSwitchForeground(hwnd uintptr, items []switchWindow) {
	if hwnd == 0 || hwnd == a.switchCurrent || !slices.ContainsFunc(items, func(item switchWindow) bool {
		return item.handle == hwnd
	}) {
		return
	}
	a.switchPrevious, a.switchCurrent = a.switchCurrent, hwnd
}

func (a *app) warmWindowSwitcher() {
	// MyGo's Windows flyouts use DirectComposition for per-pixel alpha.
	a.switcherOverlay = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray: a.tray, Focusable: true, Width: 900, Height: 500, Hidden: true,
		Content: ui.View(func(c *ui.Context) {
			if active := a.switcher; active != nil {
				a.windowSwitcherView(c, active)
			} else if warm := a.switcherWarmFrame; warm != nil {
				a.windowSwitcherView(c, warm)
			}
		}),
	})
	a.switcherOverlay.SetTitle(i18n.T("窗口切换"))
	a.switcherOverlay.OnClose(func(e *mygo.CloseEvent) {
		e.PreventDefault()
		if active := a.switcher; active != nil {
			active.dismiss()
		}
	})
	disableWindowAnimation(a.switcherOverlay)
	a.switcherOverlay.OnReadyToShow(func() { a.finishSwitcherWarmFrame() })
	const eventSystemForeground = 3
	callback := syscall.NewCallback(func(_, _ uintptr, hwnd uintptr, _, _, _, _ uintptr) uintptr {
		a.observeSwitchForeground(hwnd, a.switchWindowCache)
		return 0
	})
	hook, _, _ := user32.NewProc("SetWinEventHook").Call(eventSystemForeground, eventSystemForeground, 0, callback, 0, 0, 2) // WINEVENT_SKIPOWNPROCESS
	if hook != 0 {
		mygo.App.OnQuit(func() { user32.NewProc("UnhookWinEvent").Call(hook) })
	}
	foreground, _, _ := switchForeground.Call()
	a.positionSwitcher(foreground)
	done := make(chan struct{})
	mygo.App.OnQuit(func() { close(done) })
	go func() {
		tick := time.NewTicker(750 * time.Millisecond)
		defer tick.Stop()
		first := true
		for {
			foreground, _, _ := switchForeground.Call()
			items, err := scanSwitchWindows(foreground)
			if err == nil && len(items) > 0 {
				mygo.RunOnMain(func() {
					a.switchWindowCache = retainSwitchWindowOrder(a.switchWindowCache, items)
					if windowSwitchPreviewsEnabled {
						a.pruneWindowPreviews()
					}
					current, _, _ := switchForeground.Call()
					a.observeSwitchForeground(current, a.switchWindowCache)
					if first && a.switcher == nil {
						a.prepareSwitcherWarmFrame(items)
					}
				})
				first = false
			}
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	}()
}

// Prepare the first frame without displaying it or taking focus.
func (a *app) prepareSwitcherWarmFrame(items []switchWindow) {
	a.switcherWarmFrame = a.newWindowSwitchSession(items, 0, 0, windowScale(a.switcherOverlay))
	a.switcherOverlay.SetOpacity(0)
	a.switcherOverlay.SetIgnoreMouseEvents(true)
	a.switcherOverlay.Invalidate()
	a.switcherOverlay.ShowInactive()
	// Some compositors skip presenting a fully transparent window.
	time.AfterFunc(350*time.Millisecond, func() { mygo.RunOnMain(a.finishSwitcherWarmFrame) })
}

func (a *app) finishSwitcherWarmFrame() {
	if a.switcherWarmFrame == nil {
		return
	}
	a.switcherWarmFrame = nil
	a.switcherOverlay.Hide()
	a.switcherOverlay.SetIgnoreMouseEvents(false)
	a.switcherOverlay.SetOpacity(1)
}

func (a *app) positionSwitcher(foreground uintptr) bool {
	monitor, _, _ := switchMonitor.Call(foreground, 2) // MONITOR_DEFAULTTONEAREST
	var info struct {
		Size          uint32
		Monitor, Work nativeRect
		Flags         uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return false
	}
	b := info.Monitor
	bounds := image.Rect(int(b.Left), int(b.Top), int(b.Right), int(b.Bottom))
	if bounds != a.switcherBounds {
		placePhysical(a.switcherOverlay, bounds)
		a.switcherBounds = bounds
	}
	return true
}

func (a *app) beginWindowSwitcher() { a.openWindowSwitcher(0) }

func (a *app) openWindowSwitcher(step int) {
	if a.switcher != nil {
		a.switcher.window.Focus()
		return
	}
	a.finishSwitcherWarmFrame()
	foreground, _, _ := switchForeground.Call()
	if !a.positionSwitcher(foreground) {
		return
	}
	items := slices.DeleteFunc(slices.Clone(a.switchWindowCache), func(item switchWindow) bool {
		var pid uint32
		_, _ = windows.GetWindowThreadProcessId(windows.HWND(item.handle), &pid)
		return pid != item.pid
	})
	if len(items) == 0 {
		items, _ = scanSwitchWindows(foreground)
		if len(items) == 0 {
			return
		}
		a.switchWindowCache = retainSwitchWindowOrder(a.switchWindowCache, items)
	}
	a.observeSwitchForeground(foreground, items)
	s := a.newWindowSwitchSession(items, foreground, step, windowScale(a.switcherOverlay))
	a.switcher = s
	s.window.Invalidate()
	s.window.ShowInactive()
	foregroundSwitchWindow(s.window.NativeHandle())
	if windowSwitchPreviewsEnabled {
		s.loadPreviews()
	}
	for _, item := range s.items {
		if item.path != "" {
			if _, cached := a.launcherCache.icons[item.path]; !cached {
				a.loadLauncherIcon(item.path)
			}
		}
	}
}

// A global keyboard hook can receive the shortcut while another input
// queue owns foreground activation. Join that queue only for the focus call.
func foregroundSwitchWindow(hwnd uintptr) {
	if ok, _, _ := switchActivate.Call(hwnd); ok != 0 {
		return
	}
	foreground, _, _ := switchForeground.Call()
	frontThread, _ := windows.GetWindowThreadProcessId(windows.HWND(foreground), nil)
	targetThread, _ := windows.GetWindowThreadProcessId(windows.HWND(hwnd), nil)
	current := windows.GetCurrentThreadId()
	attach := func(thread uint32) bool {
		if thread == 0 || thread == current {
			return false
		}
		ok, _, _ := switchAttach.Call(uintptr(current), uintptr(thread), 1)
		return ok != 0
	}
	if attach(frontThread) {
		defer switchAttach.Call(uintptr(current), uintptr(frontThread), 0)
	}
	if targetThread != frontThread && attach(targetThread) {
		defer switchAttach.Call(uintptr(current), uintptr(targetThread), 0)
	}
	switchActivate.Call(hwnd)
}

func (s *windowSwitcher) dismiss() {
	if s.app.switcher == s {
		if s.previewDone != nil {
			close(s.previewDone)
		}
		s.window.Hide()
		s.app.switcher = nil
	}
}

func activateSwitchWindow(s *windowSwitcher, hwnd uintptr) {
	if minimized, _, _ := switchMinimized.Call(hwnd); minimized != 0 {
		switchRestore.Call(hwnd, 9) // SW_RESTORE
	}
	foregroundSwitchWindow(hwnd)
	s.dismiss()
	if hwnd == s.origin {
		return
	}
	// Closing the overlay or restoring a minimized window can queue its
	// own activation. Retry if Windows settles back on the original window.
	time.AfterFunc(80*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			current, _, _ := switchForeground.Call()
			if s.app.switcher == nil && current == s.origin {
				foregroundSwitchWindow(hwnd)
			}
		})
	})
}

const switchCardAspect = 1.45

func switchGridLayout(count int, width, height float32) (columns int, cardHeight, gap float32) {
	if count == 0 {
		return 1, 0, 0
	}
	bestImbalance := count
	for cols := 1; cols <= count; cols++ {
		rows := (count + cols - 1) / cols
		slot := min(width/(float32(cols)*switchCardAspect), height/float32(rows))
		size := min(float32(268), slot*0.94)
		imbalance := max(cols-rows, rows-cols)
		if size > cardHeight || (size == cardHeight && imbalance <= bestImbalance) {
			columns, cardHeight, gap = cols, size, min(14, slot-size)
			bestImbalance = imbalance
		}
	}
	return columns, cardHeight, gap
}

func (a *app) windowSwitcherView(c *ui.Context, s *windowSwitcher) {
	toolTheme(c)
	if c.Shortcut(0, ui.KeyEscape) {
		s.dismiss()
		return
	}
	cols, edge, gap := s.columns, s.cardHeight, s.gap
	if c.Shortcut(0, ui.KeyEnter) && s.selected != 0 {
		activateSwitchWindow(s, s.selected)
		return
	}
	ui.Column(c).Fill().Center().Gap(gap).Background(ui.RGBA(0, 0, 0, 0.58)).Children(func() {
		for row := 0; row < len(s.items); row += cols {
			ui.Row(c).Gap(gap).Shrink(0).Justify(ui.Center).Children(func() {
				for _, item := range s.items[row:min(row+cols, len(s.items))] {
					a.windowSwitchCard(c.Key(item.handle), s, item, edge)
				}
			})
		}
	})
}

func (a *app) windowSwitchCard(c *ui.Context, s *windowSwitcher, item switchWindow, edge float32) {
	card := ui.ButtonBase(c).Size(edge*switchCardAspect, edge).Shrink(0).Padding(edge*0.055, edge*0.10).
		Radius(min(14, edge*0.14)).Cursor(ui.CursorPointer).Description(item.title)
	fill, border := ui.RGB(27, 36, 48), rim
	if item.handle == s.selected {
		fill, border = ui.RGB(42, 69, 87), ice
	} else if card.Hovered() {
		fill = ui.RGB(37, 48, 62)
	}
	card.Background(fill).Border(1.5, border).Children(func() {
		if !windowSwitchPreviewsEnabled {
			iconSize := 1.5 * min(64, edge*0.34)
			lines := 2
			if edge < 72 {
				lines = 1
			}
			ui.Column(c).Fill().Center().Gap(min(8, edge*0.045)).Children(func() {
				a.windowSwitchIcon(c, item, iconSize)
				ui.Text(c, item.title).FillWidth().MaxLines(lines).Ellipsis("…").TextAlign(ui.Center).
					FontSize(min(18, max(8, edge*0.13))).LineHeight(1.1).FontWeight(600).TextColor(ink)
			})
			return
		}
		iconSize := min(44, edge*0.24)
		ui.Column(c).Fill().Gap(min(7, edge*0.04)).Children(func() {
			ui.Row(c).FillWidth().Height(iconSize).Shrink(0).AlignItems(ui.Center).Gap(min(8, edge*0.055)).Children(func() {
				a.windowSwitchIcon(c, item, iconSize)
				ui.Text(c, item.title).Grow(1).MinWidth(0).MaxLines(1).Ellipsis("…").
					FontSize(min(18, max(8, edge*0.12))).FontWeight(600).TextColor(ink)
			})
			ui.Box(c).FillWidth().Grow(1).MinHeight(0).Radius(min(8, edge*0.055)).Background(ui.RGB(17, 23, 31)).
				DrawOver(func(p *ui.Painter, bounds ui.Rect) {
					if preview := s.previews[item.handle]; preview != nil {
						p.Clip(bounds, min(8, edge*0.055), func() { p.Image(preview, bounds, ui.Contain) })
					}
				})
		})
	})
	if card.Clicked() {
		activateSwitchWindow(s, item.handle)
	}
}

func (a *app) windowSwitchIcon(c *ui.Context, item switchWindow, size float32) {
	if icon := a.launcherCache.icons[item.path].bitmap; icon != nil {
		ui.Image(c, icon).Size(size, size).Shrink(0)
		return
	}
	ui.Box(c).Size(size, size).Shrink(0).Radius(size * 0.22).Center().Background(ui.RGB(53, 72, 89)).Children(func() {
		ui.Text(c, launcherInitial(item.title)).FontSize(size * 0.52).FontWeight(600).TextColor(ice)
	})
}
