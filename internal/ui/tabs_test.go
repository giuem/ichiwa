package ui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/source"
	"github.com/giuem/ichiwa/internal/source/sourcetest"
)

// onTouch runs the test as on a phone or a tablet.
func onTouch(t *testing.T) {
	was := touchOS
	touchOS = true
	t.Cleanup(func() { touchOS = was })
}

// tabsApp is an app showing the first of the pages 推荐 and 排行 of a
// source, which searches with search.
func tabsApp(t *testing.T, search bool) *App {
	var caps []source.Capability
	if search {
		caps = append(caps, source.CapSearch)
	}
	src := &sourcetest.Source{InfoData: source.Info{ID: "a", Name: "甲片源", Capabilities: caps}}
	app := viewApp(t, lightPalette(), src)
	app.Nav = []source.NavItem{{ID: "home", Title: "推荐"}, {ID: "rank", Title: "排行"}}
	app.Go("home")
	return app
}

// screen is a Tester of the whole window, w by h, with a phone's bars
// along its top and bottom.
func screen(app *App, w, h int) *ui.Tester {
	tt := ui.NewTester(app.view, w, h)
	tt.SetInsets(62, 0, 34, 0)
	tt.Frame()
	return tt
}

func TestTabOf(t *testing.T) {
	for page, want := range map[string]string{
		"home":           "首页",
		"":               "首页",
		core.PageSearch:  "搜索",
		core.PageFollows: "追剧",
		core.PageHistory: "历史",
		core.PageSources: "片源",
	} {
		if got := tabs[tabOf(page)].title; got != want {
			t.Errorf("tabOf(%q) is %s, want %s", page, got, want)
		}
	}
}

// A phone shows the tabs along its bottom in place of the sidebar, the
// search tab while the source searches; a tablet and a computer, the
// sidebar.
func TestPhoneShowsTabs(t *testing.T) {
	onTouch(t)
	for _, search := range []bool{true, false} {
		tt := screen(tabsApp(t, search), 402, 874)
		bar := accessOf(t, tt, ui.RoleTabList, "标签栏")
		if bar.Bounds.Y+bar.Bounds.H < 874-34 || bar.Bounds.Y+bar.Bounds.H > 874 {
			t.Errorf("the bar is at %+v, not along the bottom", bar.Bounds)
		}
		for _, name := range []string{"首页", "追剧", "历史", "片源"} {
			accessOf(t, tt, ui.RoleTab, name)
		}
		if _, ok := tt.AccessByRole(ui.RoleTab, "搜索"); ok != search {
			t.Errorf("a source that searches %v: the search tab shows %v", search, ok)
		}
		if !accessOf(t, tt, ui.RoleTab, "首页").Selected {
			t.Error("the home tab isn't the one chosen")
		}
		if _, ok := tt.AccessByRole(ui.RoleNavigation, "主导航"); ok {
			t.Error("a phone shows the sidebar")
		}
	}
	tt := screen(tabsApp(t, true), 1180, 820)
	accessOf(t, tt, ui.RoleNavigation, "主导航")
	if _, ok := tt.AccessByRole(ui.RoleTabList, "标签栏"); ok {
		t.Error("a tablet shows the tabs")
	}
	touchOS = false
	tt = screen(tabsApp(t, true), 402, 874)
	accessOf(t, tt, ui.RoleNavigation, "主导航")
}

// A tab shows its page, and the home tab the page of the source shown
// last.
func TestTabsGoToTheirPages(t *testing.T) {
	onTouch(t)
	app := tabsApp(t, true)
	tt := screen(app, 402, 874)
	if err := tt.Click("排行"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, tc := range []struct{ tab, page string }{
		{"追剧", core.PageFollows},
		{"历史", core.PageHistory},
		{"搜索", core.PageSearch},
		{"片源", core.PageSources},
		{"首页", "rank"},
	} {
		if err := tt.Click(tc.tab); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if app.Page != tc.page {
			t.Errorf("the %s tab shows %q, want %q", tc.tab, app.Page, tc.page)
		}
		if !accessOf(t, tt, ui.RoleTab, tc.tab).Selected {
			t.Errorf("the %s tab isn't chosen on its page", tc.tab)
		}
	}
}

// The tab shown, chosen again, goes back to its first page, and there
// scrolls it to the top.
func TestTabAgainGoesBackThenUp(t *testing.T) {
	onTouch(t)
	app := tabsApp(t, true)
	tt := screen(app, 402, 874)
	app.OpenCollection(Card{Kind: source.CardCollection, ID: "person:1", Title: "大兔子"})
	tt.Frame()
	if err := tt.Click("首页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(app.Stack) != 0 || app.Page != "home" {
		t.Fatalf("the home tab again left %d pages open on %q", len(app.Stack), app.Page)
	}

	for i := range 40 {
		app.Lib.Progress("a", Card{Kind: source.CardMedia, ID: itoa(i), Title: "短剧" + itoa(i)}, "e1", 0, 10, 1, 100)
	}
	app.Go(core.PageHistory)
	tt.Frame()
	app.shelf.Y = 600
	tt.Frame()
	if app.shelf.Y == 0 {
		t.Fatal("the history doesn't scroll")
	}
	if err := tt.Click("历史"); err != nil {
		t.Fatal(err)
	}
	for range 30 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if app.shelf.Y != 0 {
		t.Errorf("the history tab again left the page scrolled to %v", app.shelf.Y)
	}
}

// The pages scroll clear of the bar: the last card of a long list comes
// out above it.
func TestPagesScrollClearOfTheBar(t *testing.T) {
	onTouch(t)
	app := tabsApp(t, true)
	for i := range 20 {
		app.Lib.Progress("a", Card{Kind: source.CardMedia, ID: itoa(i), Title: "短剧" + itoa(i)}, "e1", 0, 10, 1, 100)
	}
	app.Go(core.PageHistory)
	tt := screen(app, 402, 874)
	app.shelf.Y = 1e6
	tt.Frame()
	tt.Frame()
	bar := accessOf(t, tt, ui.RoleTabList, "标签栏")
	last, ok := tt.Find("短剧0") // the one watched first is last
	if !ok {
		t.Fatal("the last card isn't built at the end")
	}
	if last.Y+last.H > bar.Bounds.Y {
		t.Errorf("the last card ends at %v, under the bar from %v", last.Y+last.H, bar.Bounds.Y)
	}
}

// The tabs' symbols draw on a phone, which has no SF Symbols to give.
func TestTabSymbolsDraw(t *testing.T) {
	for _, tab := range tabs {
		if symbolFallbacks[tab.symbol] == nil {
			t.Errorf("the %s tab's %q has no fallback", tab.title, tab.symbol)
		}
	}
}

// A phone's search: the field takes the keyboard, which its return key
// searches with and gives back; 取消 beside it ends the search.
func TestPhoneSearch(t *testing.T) {
	onTouch(t)
	app := tabsApp(t, true)
	app.Go(core.PageSearch)
	tt := screen(app, 402, 874)
	accessOf(t, tt, ui.RoleHeading, "搜索")
	if _, ok := tt.AccessByRole(ui.RoleButton, "取消"); ok {
		t.Error("取消 shows before the search begins")
	}
	field := accessOf(t, tt, ui.RoleTextField, "搜索").Bounds
	tt.FingerDown(field.X+field.W/2, field.Y+field.H/2)
	tt.FingerUp(field.X+field.W/2, field.Y+field.H/2)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("tapped, the field takes no text")
	}
	if _, ok := tt.AccessByRole(ui.RoleHeading, "搜索"); ok {
		t.Error("the large title stays as the search begins")
	}
	accessOf(t, tt, ui.RoleButton, "取消")
	tt.Type("兔子")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if active, _ := tt.TextInputActive(); app.Search.Shown != "兔子" || active {
		t.Errorf("Enter searched %q, the field keeps the keyboard %v", app.Search.Shown, active)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.Search.Shown != "" || app.Search.Query != "" {
		t.Errorf("取消 left %q searched, %q typed", app.Search.Shown, app.Search.Query)
	}
	accessOf(t, tt, ui.RoleHeading, "搜索")
}

// A phone's page of the source: its filter rows are lines a finger
// scrolls across, tall enough to tap, and no button refreshes it, which a
// finger pulling it down does (the Tester's Mac has no overscroll to pull).
func TestPhoneCollectionPage(t *testing.T) {
	onTouch(t)
	done := make(chan func(), 8)
	rows := []FilterRow{{Key: "genre", Title: "体裁", Options: []source.FilterOption{{Title: "全部"}, {Value: "comic", Title: "漫剧"}, {Value: "real", Title: "真人剧"}}}}
	src := &sourcetest.Source{
		InfoData: source.Info{ID: "a", Name: "甲片源"},
		OnCollection: func(context.Context, source.CollectionRequest) (*source.CollectionPage, error) {
			return &source.CollectionPage{Filters: rows, Items: manyCards(0, 30)}, nil
		},
	}
	app := collectionApp(t, src, func(fn func()) { done <- fn })
	app.Nav = []source.NavItem{{ID: "home", Title: "推荐"}, {ID: "filter", Title: "筛选"}}
	app.Go("filter")
	tt := screen(app, 402, 874)
	drainer(t, done)()
	tt.Frame()
	if b := accessOf(t, tt, ui.RoleRadio, "漫剧").Bounds; b.H < 44 {
		t.Errorf("an option is %v tall", b.H)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "刷新"); ok {
		t.Error("a phone shows the refresh button")
	}
	if !accessOf(t, tt, ui.RoleTab, "筛选").Selected {
		t.Error("the page's chip isn't chosen")
	}
}

// On a phone a finger held on a record's card opens its menu, which
// forgets it: there is no pointer to show the button on its cover.
func TestPhoneRecordMenu(t *testing.T) {
	onTouch(t)
	app := tabsApp(t, true)
	app.Lib.Progress("a", Card{Kind: source.CardMedia, ID: "m1", Title: "长安"}, "e1", 0, 10, 1, 100)
	app.Go(core.PageHistory)
	tt := screen(app, 402, 874)
	if _, ok := tt.AccessByRole(ui.RoleButton, "移除“长安”的记录"); ok {
		t.Error("the cover's button is built on a phone")
	}
	card := accessOf(t, tt, ui.RoleButton, "长安").Bounds
	tt.FingerDown(card.X+card.W/2, card.Y+card.H/2)
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	tt.FingerUp(card.X+card.W/2, card.Y+card.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("移除记录"); err != nil {
		t.Fatalf("held, the card shows %q: %v", tt.Menu(), err)
	}
	tt.Frame()
	if len(app.Lib.Recent()) != 0 {
		t.Error("移除记录 kept the record")
	}
}
