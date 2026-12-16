package main

import (
	"slices"

	"cliprecorder/internal/capture"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Keep thumbnail capture and its card layout available for later.
const windowSwitchPreviewsEnabled = false

// PrintWindow is synchronous and depends on the target app. Across all
// switching sessions, at most two requests may be stuck in native code.
var windowPreviewSlots = make(chan struct{}, 2)

type cachedWindowPreview struct {
	pid    uint32
	bitmap *ui.Bitmap
}

func (a *app) pruneWindowPreviews() {
	for hwnd, preview := range a.switchPreviewCache {
		if !slices.ContainsFunc(a.switchWindowCache, func(item switchWindow) bool {
			return item.handle == hwnd && item.pid == preview.pid
		}) {
			delete(a.switchPreviewCache, hwnd)
		}
	}
}

func (s *windowSwitcher) loadPreviews() {
	s.previews = make(map[uintptr]*ui.Bitmap, len(s.items))
	s.previewDone = make(chan struct{})
	for _, item := range s.items {
		if cached := s.app.switchPreviewCache[item.handle]; cached.pid == item.pid {
			s.previews[item.handle] = cached.bitmap
		}
	}
	done := s.previewDone
	items := s.items
	go func() {
		for _, item := range items {
			select {
			case <-done:
				return
			case windowPreviewSlots <- struct{}{}:
			}
			select {
			case <-done:
				<-windowPreviewSlots
				return
			default:
			}
			go func(item switchWindow) {
				defer func() { <-windowPreviewSlots }()
				img := capture.WindowPreview(item.handle, item.pid)
				if img == nil {
					return
				}
				bitmap := ui.NewBitmap(img)
				mygo.RunOnMain(func() {
					if s.app.switcher == s {
						if s.app.switchPreviewCache == nil {
							s.app.switchPreviewCache = make(map[uintptr]cachedWindowPreview)
						}
						s.app.switchPreviewCache[item.handle] = cachedWindowPreview{pid: item.pid, bitmap: bitmap}
						s.previews[item.handle] = bitmap
						s.window.Invalidate()
					}
				})
			}(item)
		}
	}()
}
