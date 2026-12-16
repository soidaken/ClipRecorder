package main

import (
	"image"
	"testing"
)

func TestWindowSwitchGridFitsScreen(t *testing.T) {
	for _, screen := range [][2]float32{{1280, 720}, {720, 1280}, {640, 380}, {1920, 1080}} {
		for count := 1; count <= 150; count++ {
			cols, edge, gap := switchGridLayout(count, screen[0], screen[1])
			rows := (count + cols - 1) / cols
			if edge <= 0 || float32(cols)*edge*switchCardAspect+float32(cols-1)*gap > screen[0]+0.01 ||
				float32(rows)*edge+float32(rows-1)*gap > screen[1]+0.01 {
				t.Fatalf("%d cards exceed %v: %d x %d, size %g gap %g", count, screen, cols, rows, edge, gap)
			}
		}
	}
	if cols, _, _ := switchGridLayout(14, 1920, 1080); cols < 3 || cols > 6 {
		t.Fatalf("expected a compact rectangular grid, got %d", cols)
	}
}

func TestSwitchWindowOrderSurvivesFocusChanges(t *testing.T) {
	a := switchWindow{handle: 1, pid: 10, title: "A"}
	b := switchWindow{handle: 2, pid: 20, title: "B"}
	c := switchWindow{handle: 3, pid: 30, title: "C"}
	d := switchWindow{handle: 4, pid: 40, title: "D"}
	updated := b
	updated.title = "B renamed"
	got := retainSwitchWindowOrder([]switchWindow{a, b, c}, []switchWindow{d, updated, c})
	if len(got) != 3 || got[0] != updated || got[1] != c || got[2] != d {
		t.Fatalf("window order changed with focus: %+v", got)
	}
	if next := stepSwitchWindow(got, c.handle, 1); next != d.handle {
		t.Fatalf("Tab should advance from the middle card: got %d", next)
	}
	if next := stepSwitchWindow(got, d.handle, 1); next != b.handle {
		t.Fatalf("Tab should wrap to the first card: got %d", next)
	}
}

func TestWindowSwitchSessionKeepsCardPositionsUntilReopened(t *testing.T) {
	first := switchWindow{handle: 1, pid: 10, title: "A"}
	selected := switchWindow{handle: 2, pid: 20, title: "B"}
	last := switchWindow{handle: 3, pid: 30, title: "C"}
	added := switchWindow{handle: 4, pid: 40, title: "D"}
	a := &app{switcherBounds: image.Rect(0, 0, 1920, 1080), switchWindowCache: []switchWindow{first, selected, last}}
	active := a.newWindowSwitchSession(a.switchWindowCache, selected.handle, 1, 1)
	cols, height, gap := active.columns, active.cardHeight, active.gap

	a.switchWindowCache = retainSwitchWindowOrder(a.switchWindowCache, []switchWindow{added, last, first, selected})
	if len(active.items) != 3 || active.items[1] != selected || active.selected != last.handle ||
		active.columns != cols || active.cardHeight != height || active.gap != gap {
		t.Fatalf("background refresh changed the active session: %+v", active)
	}
	next := a.newWindowSwitchSession(a.switchWindowCache, selected.handle, 1, 1)
	if len(next.items) != 4 || next.items[0] != first || next.items[1] != selected || next.items[2] != last || next.items[3] != added {
		t.Fatalf("new window should be appended on reopening: %+v", next.items)
	}
}

func TestWindowSwitchSessionSelectsFirstStep(t *testing.T) {
	a := &app{switcherBounds: image.Rect(0, 0, 1920, 1080)}
	items := []switchWindow{{handle: 1}, {handle: 2}, {handle: 3}}
	for _, tc := range []struct {
		step int
		want uintptr
	}{{1, 3}, {-1, 1}, {0, 2}} {
		session := a.newWindowSwitchSession(items, 2, tc.step, 1)
		if session.selected != tc.want {
			t.Errorf("initial step %d selected %d, want %d", tc.step, session.selected, tc.want)
		}
	}
}

func TestWindowSwitchQuickTapTogglesLastTwoWindows(t *testing.T) {
	a := &app{switcherBounds: image.Rect(0, 0, 1920, 1080)}
	items := []switchWindow{{handle: 1}, {handle: 2}, {handle: 3}, {handle: 4}}
	a.observeSwitchForeground(1, items)
	a.observeSwitchForeground(3, items)
	for _, pair := range [][2]uintptr{{3, 1}, {1, 3}, {3, 1}} {
		a.observeSwitchForeground(pair[0], items)
		s := a.newWindowSwitchSession(items, pair[0], 1, 1)
		if s.selected != pair[1] || s.items[0].handle != 1 || s.items[2].handle != 3 {
			t.Fatalf("from %d selected %d, want %d without reordering", pair[0], s.selected, pair[1])
		}
	}
}

func TestWindowSwitcherArrowMovesOnlyHighlight(t *testing.T) {
	s := &windowSwitcher{
		items:   []switchWindow{{handle: 1}, {handle: 2}, {handle: 3}, {handle: 4}, {handle: 5}},
		columns: 3, selected: 2,
	}
	for _, tc := range []struct {
		action altTabAction
		want   uintptr
	}{{altTabRight, 3}, {altTabRight, 3}, {altTabDown, 5}, {altTabLeft, 4}, {altTabUp, 1}} {
		s.moveHighlight(tc.action)
		if s.selected != tc.want {
			t.Fatalf("action %d selected %d, want %d", tc.action, s.selected, tc.want)
		}
	}
}
