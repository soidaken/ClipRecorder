package main

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"cliprecorder/internal/i18n"
	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

type altTabAction int

const (
	altTabNext altTabAction = iota
	altTabPrevious
	altTabRepeatNext
	altTabRepeatPrevious
	altTabCommit
	altTabCancel
	altTabLeft
	altTabUp
	altTabRight
	altTabDown
)

const (
	altTabRepeatDelayMillis = 500
	altTabRepeatMillis      = 50
)

func (a *app) installAltTab() {
	keyState := user32.NewProc("GetAsyncKeyState")
	down := func(key uintptr) bool {
		state, _, _ := keyState.Call(key)
		return state&0x8000 != 0
	}

	// Keep window enumeration and rendering outside the keyboard callback.
	var mu sync.Mutex
	var pending []altTabAction
	wake := make(chan struct{}, 1)
	enqueue := func(action altTabAction) {
		mu.Lock()
		pending = append(pending, action)
		mu.Unlock()
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	// The repeat timer runs on the hook thread, independently of the
	// keyboard repeat delay and rate configured in Windows.
	setTimer := user32.NewProc("SetTimer")
	killTimer := user32.NewProc("KillTimer")
	var repeatTimer uintptr
	var repeatStarted bool
	stopRepeat := func() {
		if repeatTimer != 0 {
			killTimer.Call(0, repeatTimer)
			repeatTimer = 0
		}
	}
	var held, tabDown, escapeDown bool
	var arrowDown [4]bool
	callback := syscall.NewCallback(func(code int32, message uintptr, data unsafe.Pointer) uintptr {
		if code == 0 {
			event := (*struct{ key, scan, flags uint32 })(data)
			const keyUp, altDown = 0x80, 0x20
			up := event.flags&keyUp != 0
			switch event.key {
			case 0x09: // Tab
				if tabDown {
					if up {
						tabDown = false
						stopRepeat()
					}
					return 1
				}
				if !up && event.flags&altDown != 0 && !down(0x11) && !down(0x5b) && !down(0x5c) {
					tabDown, held = true, true
					action := altTabNext
					if down(0x10) {
						action = altTabPrevious
					}
					enqueue(action)
					repeatStarted = false
					repeatTimer, _, _ = setTimer.Call(0, 0, altTabRepeatDelayMillis, 0)
					return 1
				}
			case 0x25, 0x26, 0x27, 0x28: // Left, Up, Right, Down
				index := event.key - 0x25
				if up {
					if arrowDown[index] {
						arrowDown[index] = false
						return 1
					}
				} else if held || arrowDown[index] {
					arrowDown[index] = true
					if held && !tabDown {
						enqueue(altTabLeft + altTabAction(index))
					}
					return 1
				}
			case 0x1b: // Esc
				if up && escapeDown {
					escapeDown = false
					return 1
				}
				if !up && (held || escapeDown) {
					held, escapeDown = false, true
					stopRepeat()
					enqueue(altTabCancel)
					return 1
				}
			case 0x12, 0xa4, 0xa5: // Alt, left Alt, right Alt
				if up && held {
					held = false
					stopRepeat()
					enqueue(altTabCommit)
				}
			}
		}
		result, _, _ := pickerNext.Call(0, uintptr(code), message, uintptr(data))
		return result
	})
	// Windows can silently remove a low-level hook when its owning thread
	// stalls. Give it a message pump independent of the tray and window UI.
	done := make(chan struct{})
	type hookMessage struct {
		hwnd           uintptr
		message        uint32
		wParam, lParam uintptr
		time           uint32
		x, y           int32
		private        uint32
	}
	postThreadMessage := user32.NewProc("PostThreadMessageW")
	ready := make(chan uint32, 1)
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		var msg hookMessage
		user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
		hook, _, err := pickerHook.Call(13, callback, 0, 0) // WH_KEYBOARD_LL
		if hook == 0 {
			startupLog("Alt+Tab hook: %v", err)
			ready <- 0
			return
		}
		defer pickerUnhook.Call(hook)
		defer stopRepeat()
		startupLog("Alt+Tab hook installed on input thread")
		ready <- windows.GetCurrentThreadId()
		getMessage := user32.NewProc("GetMessageW")
		for {
			result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(result) <= 0 {
				if int32(result) < 0 {
					startupLog("Alt+Tab input loop: %v", err)
				}
				return
			}
			const wmTimer = 0x0113
			if msg.message == wmTimer && repeatTimer != 0 && msg.wParam == repeatTimer && held && tabDown {
				action := altTabRepeatNext
				if down(0x10) {
					action = altTabRepeatPrevious
				}
				enqueue(action)
				if !repeatStarted {
					stopRepeat()
					repeatStarted = true
					repeatTimer, _, _ = setTimer.Call(0, 0, altTabRepeatMillis, 0)
				}
			}
		}
	}()
	thread := <-ready
	if thread == 0 {
		a.notify(i18n.T("快捷键注册失败"), "Alt+Tab")
		return
	}
	mygo.App.OnQuit(func() { postThreadMessage.Call(uintptr(thread), 0x12, 0, 0) }) // WM_QUIT
	go func() {
		for {
			select {
			case <-done:
				return
			case <-wake:
				mu.Lock()
				actions := pending
				pending = nil
				mu.Unlock()
				mygo.RunOnMain(func() {
					for _, action := range actions {
						a.handleAltTab(action)
					}
				})
			}
		}
	}()
}

func (a *app) handleAltTab(action altTabAction) {
	s := a.switcher
	switch action {
	case altTabCommit:
		if s != nil && s.altTab {
			if s.selected == 0 {
				s.dismiss()
			} else {
				activateSwitchWindow(s, s.selected)
			}
		}
	case altTabCancel:
		if s != nil && s.altTab {
			s.dismiss()
		}
	case altTabLeft, altTabUp, altTabRight, altTabDown:
		if s != nil && s.altTab {
			s.moveHighlight(action)
			s.window.Invalidate()
		}
	case altTabNext, altTabPrevious, altTabRepeatNext, altTabRepeatPrevious:
		step := 1
		if action == altTabPrevious || action == altTabRepeatPrevious {
			step = -1
		}
		if s == nil {
			if action == altTabNext || action == altTabPrevious {
				a.openWindowSwitcher(step)
			}
			return
		}
		s.altTab = true
		items := s.items
		s.selected = stepSwitchWindow(items, s.selected, step)
		s.window.Invalidate()
	}
}

func stepSwitchWindow(items []switchWindow, current uintptr, step int) uintptr {
	if len(items) == 0 {
		return 0
	}
	for i, item := range items {
		if item.handle == current {
			return items[(i+step%len(items)+len(items))%len(items)].handle
		}
	}
	if step < 0 {
		return items[len(items)-1].handle
	}
	return items[0].handle
}

func (s *windowSwitcher) moveHighlight(action altTabAction) {
	for i, item := range s.items {
		if item.handle != s.selected {
			continue
		}
		col := i % s.columns
		next := i
		switch action {
		case altTabLeft:
			if col > 0 {
				next--
			}
		case altTabRight:
			if col+1 < s.columns && i+1 < len(s.items) {
				next++
			}
		case altTabUp:
			if i >= s.columns {
				next -= s.columns
			}
		case altTabDown:
			if i-col+s.columns < len(s.items) {
				next = min(i+s.columns, len(s.items)-1)
			}
		}
		s.selected = s.items[next].handle
		return
	}
}
