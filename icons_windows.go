package main

import (
	"embed"
	"log"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed icons/*.svg
var iconFiles embed.FS

var (
	iconMu    sync.Mutex
	iconCache = map[string]*ui.SVG{}
)

// icon returns a Fluent icon by its file stem, in its regular (outline) or
// filled weight. Filled marks the active state, as Windows 11 toolbars do.
func icon(name string, filled bool) *ui.SVG {
	weight := "regular"
	if filled {
		weight = "filled"
	}
	key := name + "_" + weight
	iconMu.Lock()
	defer iconMu.Unlock()
	if svg, ok := iconCache[key]; ok {
		return svg
	}
	data, err := iconFiles.ReadFile("icons/" + key + ".svg")
	if err != nil {
		log.Printf("missing icon %s: %v", key, err)
		data, _ = iconFiles.ReadFile("icons/circle_regular.svg")
	}
	svg := ui.MustParseSVG(data)
	iconCache[key] = svg
	return svg
}

// iconButton is a square, borderless toolbar button showing one icon: the
// outline weight at rest, the filled weight in the accent tint when active.
func iconButton(c *ui.Context, name, label string, active bool) ui.Element {
	return iconButtonWithTip(c, name, label, label, active, true)
}

func iconButtonSized(c *ui.Context, name, label string, active, enabled bool) ui.Element {
	return iconButtonWithTip(c, name, label, label, active, enabled)
}

func iconButtonWithTip(c *ui.Context, name, label, tip string, active, enabled bool) ui.Element {
	b := ui.ButtonBase(c).Size(32, 32).Radius(controlRadius).Cursor(ui.CursorPointer).FocusRing(false).
		Label(label).Tooltip(tip).Disabled(!enabled)
	fill, color := ui.Transparent, ink
	switch {
	case !enabled:
		color = ui.RGBA(242, 245, 248, 0.32)
	case active:
		fill, color = ui.RGBA(185, 221, 246, 0.18), ice
	case b.Pressed():
		fill = ui.RGBA(255, 255, 255, 0.05)
	case b.Hovered():
		fill = ui.RGBA(255, 255, 255, 0.09)
	}
	b.Background(fill).Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).Justify(ui.Center).PassThrough().Children(func() {
			ui.Icon(c, icon(name, active)).Size(20, 20).TextColor(color).PassThrough()
		})
	})
	return b
}
