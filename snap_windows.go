package main

import (
	"image"
	"syscall"
	"unsafe"
)

var (
	snapEnumWindows     = user32.NewProc("EnumWindows")
	snapIsVisible       = user32.NewProc("IsWindowVisible")
	snapIsIconic        = user32.NewProc("IsIconic")
	snapGetWindowRect   = user32.NewProc("GetWindowRect")
	snapGetWindowLong   = user32.NewProc("GetWindowLongPtrW")
	snapGetClassName    = user32.NewProc("GetClassNameW")
	snapDwmGetAttribute = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
	snapEnumCallback    uintptr
	snapCollect         func(hwnd uintptr)
)

// visibleWindowRects lists the top-level windows on screen, front to back,
// as they look (DWM's frame, without the invisible resize borders), clipped
// to the desktop. Selection snaps to the first one under the pointer.
// It must run before the selection overlay shows, which would cover them.
func visibleWindowRects(desktop image.Rectangle) []image.Rectangle {
	var rects []image.Rectangle
	snapCollect = func(hwnd uintptr) {
		if r, ok := snapWindowRect(hwnd); ok {
			if r = r.Intersect(desktop); r.Dx() >= 24 && r.Dy() >= 24 {
				rects = append(rects, r)
			}
		}
	}
	if snapEnumCallback == 0 {
		snapEnumCallback = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
			if snapCollect != nil {
				snapCollect(hwnd)
			}
			return 1
		})
	}
	snapEnumWindows.Call(snapEnumCallback, 0)
	snapCollect = nil
	return rects
}

func snapWindowRect(hwnd uintptr) (image.Rectangle, bool) {
	if v, _, _ := snapIsVisible.Call(hwnd); v == 0 {
		return image.Rectangle{}, false
	}
	if v, _, _ := snapIsIconic.Call(hwnd); v != 0 {
		return image.Rectangle{}, false
	}
	const gwlExStyle = ^uintptr(19) // -20
	const wsExToolWindow, wsExTransparent, wsExNoActivate = 0x80, 0x20, 0x08000000
	exStyle, _, _ := snapGetWindowLong.Call(hwnd, gwlExStyle)
	if exStyle&(wsExTransparent|wsExNoActivate) != 0 {
		return image.Rectangle{}, false
	}
	// Cloaked windows (other virtual desktops, suspended UWP apps) report a
	// size but are not on screen.
	var cloaked uint32
	if ok, _, _ := snapDwmGetAttribute.Call(hwnd, 14, uintptr(unsafe.Pointer(&cloaked)), 4); ok == 0 && cloaked != 0 {
		return image.Rectangle{}, false
	}
	var class [64]uint16
	snapGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	switch syscall.UTF16ToString(class[:]) {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
		// The desktop and taskbars: the whole screen is the better target.
		return image.Rectangle{}, false
	}
	var r nativeRect
	if ok, _, _ := snapDwmGetAttribute.Call(hwnd, 9, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); ok != 0 {
		snapGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	}
	rect := image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
	if exStyle&wsExToolWindow != 0 && (rect.Dx() < 80 || rect.Dy() < 40) {
		return image.Rectangle{}, false
	}
	return rect, !rect.Empty()
}

// monitorRects lists the monitors' full bounds, the fallback snap targets
// where no window is under the pointer.
// Callbacks are a finite resource in Go on Windows: make this one once.
var (
	snapMonitorCallback uintptr
	snapMonitors        []image.Rectangle
)

func monitorRects() []image.Rectangle {
	snapMonitors = nil
	if snapMonitorCallback == 0 {
		snapMonitorCallback = syscall.NewCallback(func(_, _ uintptr, r *nativeRect, _ uintptr) uintptr {
			snapMonitors = append(snapMonitors, image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)))
			return 1
		})
	}
	user32.NewProc("EnumDisplayMonitors").Call(0, 0, snapMonitorCallback, 0)
	return snapMonitors
}
