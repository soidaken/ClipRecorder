package main

import (
	"cliprecorder/internal/i18n"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

const uiFont = "Microsoft YaHei UI, Segoe UI, sans-serif"

// latinFont sets digits, shortcuts and other Latin-only text in Windows 11's
// own face, falling back to Segoe UI on Windows 10.
const latinFont = "Segoe UI Variable Text, Segoe UI"

// Windows 11 rounds flyouts and panels by 8 px and controls by 4–5 px.
const (
	panelRadius   = float32(8)
	controlRadius = float32(5)
)

var (
	ink   = ui.RGB(242, 245, 248)
	muted = ui.RGB(168, 179, 190)
	ice   = ui.RGB(185, 221, 246)
	rim   = ui.RGBA(255, 255, 255, 0.16)
	// recordRed is the one red of the app: recording, and nothing else.
	recordRed  = ui.RGB(255, 106, 106)
	pauseAmber = ui.RGB(245, 189, 65)
	// panelSurface is the opaque dark of flyouts that sit on the desktop
	// rather than over a frozen capture.
	panelSurface = ui.RGB(32, 36, 42)
	// accentText is the dark text on the accent fill.
	accentText = ui.RGB(20, 32, 44)
)

func toolTheme(c *ui.Context) {
	t := ui.DarkTheme()
	t.Font, t.FontSize, t.Radius = uiFont, 13, controlRadius
	t.Background = ui.Transparent
	t.Text, t.TextMuted = ink, muted
	t.Accent, t.AccentText = ice, accentText
	t.Focus = ui.RGBA(185, 221, 246, 0.7)
	t.Surface = ui.RGB(40, 45, 53)
	t.Inverse, t.InverseText = ui.RGB(52, 58, 66), ink
	c.SetTheme(t)
}

func glassPanel(e ui.Element) ui.Element {
	return e.Radius(panelRadius).Material(glass.Glass{Tint: ui.RGBA(22, 28, 35, 0.72)}).
		Border(1, rim).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.28))
}

// toolButton is a text button of the dark capture UI; primary ones take the
// accent fill.
func toolButton(c *ui.Context, label string, primary, enabled bool) ui.Element {
	b := ui.ButtonBase(c).Height(32).Padding(0, 14).Gap(6).Radius(controlRadius).
		Disabled(!enabled).Cursor(ui.CursorPointer).AlignItems(ui.Center)
	fill, edge, color := ui.RGBA(255, 255, 255, 0.07), ui.RGBA(255, 255, 255, 0.1), ink
	if primary {
		fill, edge, color = ice, ui.RGBA(255, 255, 255, 0.3), accentText
	}
	if !enabled {
		fill, edge, color = ui.RGBA(255, 255, 255, 0.045), ui.RGBA(255, 255, 255, 0.06), muted
	} else if b.Pressed() {
		fill = fill.Mix(ui.RGB(0, 0, 0), 0.12)
	} else if b.Hovered() {
		fill = fill.Mix(ui.RGB(255, 255, 255), 0.12)
	}
	b.Background(fill).Border(1, edge)
	b.Children(func() { ui.Text(c, label).FontWeight(500).TextColor(color).SingleLine() })
	return b
}

// accentButton is the one primary action of a toolbar: an icon and a label
// on the accent fill, as Windows 11 command bars mark theirs.
func accentButton(c *ui.Context, iconName, label string, enabled bool) ui.Element {
	b := ui.ButtonBase(c).Height(32).Padding(0, 14, 0, 11).Gap(6).Radius(controlRadius).
		Disabled(!enabled).Cursor(ui.CursorPointer).AlignItems(ui.Center).Shrink(0)
	fill, color := ice, accentText
	if !enabled {
		fill, color = ui.RGBA(185, 221, 246, 0.3), ui.RGBA(20, 32, 44, 0.6)
	} else if b.Pressed() {
		fill = ice.Mix(ui.RGB(0, 0, 0), 0.12)
	} else if b.Hovered() {
		fill = ice.Mix(ui.RGB(255, 255, 255), 0.18)
	}
	b.Background(fill).Border(1, ui.RGBA(255, 255, 255, 0.3)).Children(func() {
		if iconName != "" {
			ui.Icon(c, icon(iconName, true)).Size(16, 16).TextColor(color).PassThrough()
		}
		ui.Text(c, label).FontWeight(600).TextColor(color).SingleLine().PassThrough()
	})
	return b
}

// toggleChip is an on/off option with an icon, for the recording toolbar:
// outline icon when off, filled icon in the accent tint when on.
func toggleChip(c *ui.Context, on *bool, iconName, label string) ui.Element {
	b := ui.CheckboxBase(c, on).Height(32).Gap(6).Padding(0, 10).Radius(controlRadius).
		Cursor(ui.CursorPointer).FocusRing(false).Shrink(0).Label(label).AlignItems(ui.Center)
	fill, color := ui.Transparent, muted
	if *on {
		fill, color = ui.RGBA(185, 221, 246, 0.16), ice
	} else if b.Hovered() {
		fill = ui.RGBA(255, 255, 255, 0.08)
	}
	b.Background(fill).Children(func() {
		ui.Icon(c, icon(iconName, *on)).Size(18, 18).TextColor(color).PassThrough()
		ui.Text(c, label).FontSize(12).TextColor(color).SingleLine().PassThrough()
	})
	return b
}

func frameRateControl(c *ui.Context, index *int) {
	choiceControl(c, index, 0, "30", "60")
}

func choiceControl(c *ui.Context, index *int, width float32, labels ...string) {
	choiceControlEnabled(c, index, width, nil, labels...)
}

// choiceControlEnabled is a segmented control. A zero width sizes every
// segment by its label.
func choiceControlEnabled(c *ui.Context, index *int, width float32, enabled []bool, labels ...string) {
	ui.Row(c).AlignSelf(ui.Start).Padding(2).Gap(2).Radius(controlRadius + 1).Background(ui.RGBA(0, 0, 0, 0.2)).Shrink(0).Children(func() {
		for i, label := range labels {
			active := enabled == nil || enabled[i]
			b := ui.ButtonBase(c.Key(label)).Height(28).Radius(controlRadius).Disabled(!active).Cursor(ui.CursorPointer).
				AlignItems(ui.Center).Justify(ui.Center)
			if width > 0 {
				b.Width(width)
			} else {
				b.Padding(0, 10)
			}
			if active && b.Clicked() {
				*index = i
			}
			color := muted
			if *index == i {
				b.Background(ui.RGBA(255, 255, 255, 0.14))
				color = ink
			} else if active && b.Hovered() {
				b.Background(ui.RGBA(255, 255, 255, 0.06))
			}
			b.Role(ui.RoleRadio).Checked(*index == i).Children(func() {
				ui.Text(c, label).Font(uiFont).FontSize(12).TextColor(color).SingleLine()
			})
		}
	})
}

// recordingPauseButton toggles between Pause (F1) and Resume (F2) on the
// floating recording bar. While paused, Resume takes the accent fill so the
// state is clear in peripheral vision.
func recordingPauseButton(c *ui.Context, paused, enabled bool) ui.Element {
	iconName, label, key, tip := "pause", i18n.T("暂停"), "F1", i18n.T("暂停录制")+"  F1"
	if paused {
		iconName, label, key, tip = "play", i18n.T("继续"), "F2", i18n.T("继续录制")+"  F2"
	}
	b := ui.ButtonBase(c).Height(32).Padding(0, 10, 0, 9).Gap(6).Radius(controlRadius).Disabled(!enabled).
		Cursor(ui.CursorPointer).AlignItems(ui.Center).Shrink(0).Tooltip(tip)
	fill, edge, fg, keyColor := ui.RGBA(255, 255, 255, 0.08), ui.RGBA(255, 255, 255, 0.12), ink, muted
	if paused {
		fill, edge, fg, keyColor = ice, ui.RGBA(255, 255, 255, 0.3), accentText, ui.RGBA(20, 32, 44, 0.7)
	}
	if !enabled {
		fill, edge, fg, keyColor = ui.RGBA(255, 255, 255, 0.045), ui.RGBA(255, 255, 255, 0.06), muted, muted
	} else if b.Pressed() {
		fill = fill.Mix(ui.RGB(0, 0, 0), 0.12)
	} else if b.Hovered() {
		fill = fill.Mix(ui.RGB(255, 255, 255), 0.14)
	}
	b.Background(fill).Border(1, edge).Children(func() {
		ui.Icon(c, icon(iconName, paused)).Size(15, 15).TextColor(fg).PassThrough()
		ui.Text(c, label).TextColor(fg).FontWeight(500).SingleLine().PassThrough()
		ui.Text(c, key).Font(latinFont).FontSize(10).FontWeight(600).TextColor(keyColor).SingleLine().PassThrough()
	})
	return b
}

// recordingStopButton is the Stop of the recording bar: a red square and the
// word, with the shortcut in its tooltip.
func recordingStopButton(c *ui.Context, enabled bool) ui.Element {
	b := ui.ButtonBase(c).Height(32).Padding(0, 12, 0, 10).Gap(7).Radius(controlRadius).Disabled(!enabled).
		Cursor(ui.CursorPointer).AlignItems(ui.Center).Tooltip(i18n.T("停止录制") + "  Ctrl+Shift+T")
	fill := ui.RGBA(255, 255, 255, 0.08)
	if enabled && b.Pressed() {
		fill = ui.RGBA(255, 255, 255, 0.04)
	} else if enabled && b.Hovered() {
		fill = ui.RGBA(255, 255, 255, 0.15)
	}
	b.Background(fill).Border(1, ui.RGBA(255, 255, 255, 0.12)).Children(func() {
		color := recordRed
		if !enabled {
			color = muted
		}
		ui.Box(c).Size(10, 10).Radius(2).Background(color)
		ui.Text(c, i18n.T("停止")).TextColor(ink).FontWeight(500).SingleLine()
	})
	return b
}

// encoderBadge marks the encoder the current parameters will use: hardware
// in the toolbar accent, software in neutral grey.
func encoderBadge(c *ui.Context, hardware bool, detail string) ui.Element {
	label := i18n.T("软编")
	fill, edge, color := ui.RGBA(255, 255, 255, 0.06), ui.RGBA(255, 255, 255, 0.12), muted
	if hardware {
		label, fill, edge, color = i18n.T("硬编"), ui.RGBA(185, 221, 246, 0.16), ui.RGBA(185, 221, 246, 0.4), ice
	}
	b := ui.Row(c).Height(20).Padding(0, 7).Radius(4).Shrink(0).AlignItems(ui.Center).
		Background(fill).Border(1, edge)
	b.Children(func() {
		ui.Text(c, label).FontSize(11).FontWeight(600).TextColor(color).SingleLine()
	})
	if detail != "" {
		b = b.Tooltip(detail)
	}
	return b
}

// toolbarSeparator is the hairline between groups of a toolbar.
func toolbarSeparator(c *ui.Context) {
	ui.Box(c).Size(1, 20).Shrink(0).Margin(0, 4).Background(ui.RGBA(255, 255, 255, 0.12))
}
