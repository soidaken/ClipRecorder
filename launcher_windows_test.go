package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"image"
	"testing"
	"time"
)

func TestLauncherSearch(t *testing.T) {
	entries := []launcherEntry{{Name: "网易云音乐", Path: `C:\Apps\music.exe`}, {Name: "Cloud Player", Path: `C:\Apps\player.exe`}}
	for _, q := range []string{"网", "网易", "网易音", "music.exe"} {
		got := launcherResults(entries, q)
		if len(got) != 1 || got[0].Name != "网易云音乐" {
			t.Errorf("%q: %+v", q, got)
		}
	}
	if got := launcherResults(entries, "不存在"); len(got) != 0 {
		t.Fatalf("unexpected match: %+v", got)
	}
}
func TestLauncherHistoryMovesToFrontAndLimitsToTen(t *testing.T) {
	var history []launcherEntry
	for i := 0; i < 12; i++ {
		history = recentLauncherEntry(history, launcherEntry{Name: fmt.Sprint(i), Path: fmt.Sprint(i)})
	}
	if len(history) != 10 || history[0].Name != "11" || history[9].Name != "2" {
		t.Fatalf("unexpected history: %+v", history)
	}
	history = recentLauncherEntry(history, launcherEntry{Name: "5", Path: "5"})
	if len(history) != 10 || history[0].Name != "5" {
		t.Fatalf("duplicate handling: %+v", history)
	}
	for _, v := range history[1:] {
		if v.Path == "5" {
			t.Fatal("duplicate entry")
		}
	}
}

func TestLauncherViewSearchAndHistoryGrid(t *testing.T) {
	l := &launcher{}
	a := &app{launcher: l, launcherCache: launcherCache{entries: []launcherEntry{{Name: "网易云音乐", Path: `C:\Apps\music.exe`}}, iconPending: map[string]bool{}}}
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("记录%d", i)
		l.history = append(l.history, launcherEntry{Name: name, Path: fmt.Sprintf(`C:\Apps\%d.exe`, i)})
	}
	for _, e := range append(a.launcherCache.entries, l.history...) {
		a.launcherCache.iconPending[e.Path] = true
	}

	tt := ui.NewTester(func(c *ui.Context) { a.launcherView(c, l) }, 600, 590)
	first, ok := tt.Find("记录0")
	if !ok {
		t.Fatal("history missing")
	}
	fifth, ok := tt.Find("记录4")
	if !ok {
		t.Fatal("fifth entry missing")
	}
	sixth, ok := tt.Find("记录5")
	if !ok {
		t.Fatal("second row missing")
	}
	if first.Y != fifth.Y || sixth.Y <= first.Y {
		t.Fatalf("history is not in rows of five: first=%+v fifth=%+v sixth=%+v", first, fifth, sixth)
	}
	tt.Type("网易")
	if !tt.HasText("网易云音乐") {
		t.Fatal("search result missing")
	}
}

func TestLauncherPinyinAndEnglishSearch(t *testing.T) {
	entries := []launcherEntry{indexLauncherEntry(launcherEntry{Name: "网易云音乐", Path: `C:\Apps\cloud.exe`}), indexLauncherEntry(launcherEntry{Name: "wangyi editor", Path: `C:\Apps\editor.exe`})}
	for _, q := range []string{"wangyi", "wangyiyunyinyue", "wangyiyunyinle", "wyyy"} {
		got := launcherResults(entries, q)
		found := false
		for _, item := range got {
			if item.Name == "网易云音乐" {
				found = true
			}
		}
		if !found {
			t.Errorf("%q did not match Chinese name: %+v", q, got)
		}
	}
	got := launcherResults(entries, "wangyi")
	if len(got) != 2 {
		t.Fatalf("Chinese and English should both match: %+v", got)
	}
}

func TestLauncherPinyinWholeSyllablesRankFirst(t *testing.T) {
	entries := []launcherEntry{indexLauncherEntry(launcherEntry{Name: "网银助手", Path: `C:\bank.exe`}), indexLauncherEntry(launcherEntry{Name: "网易云音乐", Path: `C:\music.exe`})}
	got := launcherResults(entries, "wangyi")
	if len(got) != 2 || got[0].Name != "网易云音乐" {
		t.Fatalf("whole syllables should rank before partial matches: %+v", got)
	}
}
func TestLauncherMultilineNameAndFirstResultHighlight(t *testing.T) {
	name := "这是一个非常非常非常长的应用程序名称"
	l := &launcher{query: "这是"}
	a := &app{launcher: l, launcherCache: launcherCache{entries: []launcherEntry{{Name: name, Path: `C:\x.exe`}}, icons: map[string]launcherIconData{}}}
	a.launcherCache.icons[`C:\x.exe`] = launcherIconData{bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))}

	tt := ui.NewTester(func(c *ui.Context) { a.launcherView(c, l) }, 600, 490)
	r, ok := tt.Find(name)
	if !ok {
		t.Fatal("long name missing")
	}
	if r.H < 25 || r.W > 93 {
		t.Fatalf("name is not limited to two lines: %+v", r)
	}
	p := tt.Image().RGBAAt(int(r.X+3), int(r.Y-45))
	if p.B <= p.R {
		t.Fatalf("first result not highlighted: %+v", p)
	}
	tt.Move(r.X+r.W/2, r.Y-20)
	tt.Advance(700 * time.Millisecond)
	count := 0
	for _, text := range tt.Texts() {
		if text == name {
			count++
		}
	}
	if count < 2 {
		t.Fatal("hover tooltip does not show the complete name")
	}
}

func TestLauncherArrowNavigation(t *testing.T) {
	l := &launcher{query: "app"}
	a := &app{launcher: l, launcherCache: launcherCache{iconPending: map[string]bool{}}}
	for i := 0; i < 7; i++ {
		e := launcherEntry{Name: fmt.Sprintf("app%d", i), Path: fmt.Sprintf(`C:\a%d.exe`, i)}
		a.launcherCache.entries = append(a.launcherCache.entries, e)
		a.launcherCache.iconPending[e.Path] = true
	}
	for i := 0; i < 3; i++ {
		e := launcherEntry{Name: fmt.Sprintf("history%d", i), Path: fmt.Sprintf(`C:\h%d.exe`, i)}
		l.history = append(l.history, e)
		a.launcherCache.iconPending[e.Path] = true
	}

	tt := ui.NewTester(func(c *ui.Context) { a.launcherView(c, l) }, 600, 490)
	check := func(section, index int) {
		t.Helper()
		if l.selectedSection != section || l.selectedIndex != index {
			t.Fatalf("got %d/%d want %d/%d", l.selectedSection, l.selectedIndex, section, index)
		}
	}
	check(0, 0)
	tt.Key(0, ui.KeyRight)
	check(0, 1)
	tt.Key(0, ui.KeyDown)
	check(0, 6)
	tt.Key(0, ui.KeyDown)
	check(1, 1)
	tt.Key(0, ui.KeyLeft)
	check(1, 0)
	tt.Key(0, ui.KeyUp)
	check(0, 5)
	selected, ok := l.selectedEntry(launcherResults(a.launcherCache.entries, l.query))
	if !ok || selected.Name != "app5" {
		t.Fatalf("selected entry: %+v, %v", selected, ok)
	}
	tt.Compose("网", 1)
	beforeSection, beforeIndex := l.selectedSection, l.selectedIndex
	tt.Key(0, ui.KeyRight)
	if l.selectedSection != beforeSection || l.selectedIndex != beforeIndex {
		t.Fatalf("arrow key interrupted IME composition: before=%d/%d after=%d/%d query=%q", beforeSection, beforeIndex, l.selectedSection, l.selectedIndex, l.query)
	}
}
func TestLauncherCacheRefreshInvalidatesSearch(t *testing.T) {
	var cache launcherCache
	old := []launcherEntry{{Name: "App", Path: "old.exe"}}
	cache.setEntries(old)
	if got := cache.search(" APP "); len(got) != 1 || got[0].Path != old[0].Path {
		t.Fatalf("initial search: %+v", got)
	}
	if cache.setEntries(old) || len(cache.results) != 1 {
		t.Fatal("unchanged index should preserve cached queries")
	}
	cache.search("new")
	cache.setEntries([]launcherEntry{{Name: "New App", Path: "new.exe"}})
	for _, q := range []string{"new", "app"} {
		if got := cache.search(q); len(got) != 1 || got[0].Name != "New App" {
			t.Fatalf("stale cached query %q: %+v", q, got)
		}
	}
}
