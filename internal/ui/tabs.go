package ui

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// The phone's shell (formTabs): the pages fill the screen, and a bar of
// tabs floats over their bottom, as iOS 26's.

// tab is a tab of the bar: its name, its SF Symbol, and the page it shows,
// "" for the pages of the source shown, which the home tab holds.
type tab struct {
	title, symbol, page string
	// search sets it apart at the bar's end, as iOS's search tab, and
	// shows it only while the source searches.
	search bool
}

// tabs are the tabs, in the order the bar shows them.
var tabs = []tab{
	{title: "首页", symbol: "house.fill"},
	{title: "追剧", symbol: "heart.fill", page: core.PageFollows},
	{title: "历史", symbol: "clock.fill", page: core.PageHistory},
	{title: "片源", symbol: "puzzlepiece.extension.fill", page: core.PageSources},
	{title: "搜索", symbol: "magnifyingglass", page: core.PageSearch, search: true},
}

// tabOf is the tab that holds page: the home tab for the source's pages.
func tabOf(page string) int {
	for i, t := range tabs {
		if t.page != "" && t.page == page {
			return i
		}
	}
	return 0
}

// The bar's measures: its height, how far it keeps from the screen's sides,
// and from its bottom edge where the system's bar is below it.
const (
	tabBarH     = 62
	tabBarSide  = 16
	tabBarFloor = 21
	// keyboardAtLeast tells a keyboard from the system's bars in the
	// window's bottom inset: they are far less tall.
	keyboardAtLeast = 120
)

// insets are how far in from each edge of the screen the system's bars
// and cutouts reach, which the root keeps its content inside.
type insets struct{ top, right, bottom, left float32 }

// tabBarClear is how far the bar reaches above the bottom of the safe
// area, and some room: what the pages leave at their bottom to scroll
// clear of it.
func tabBarClear(bottom float32) float32 {
	return tabBarH - sinkOf(bottom) + 12
}

// sinkOf is how far the bar goes down into a bottom inset of bottom.
func sinkOf(bottom float32) float32 {
	if bottom <= 0 {
		return -8
	}
	return bottom - tabBarFloor
}

// homePage is the page the home tab shows: the source's page shown last,
// while the source has it, or its first.
func (app *App) homePage() string {
	for _, it := range app.Nav {
		if it.ID == app.home {
			return app.home
		}
	}
	if len(app.Nav) > 0 {
		return app.Nav[0].ID
	}
	return ""
}

// chooseTab shows the tab i. On the tab shown, it goes back to the tab's
// first page, and once there scrolls it to its top, as iOS does.
func (app *App) chooseTab(i int) {
	if i != tabOf(app.Page) {
		page := tabs[i].page
		if page == "" {
			page = app.homePage()
		}
		app.Go(page)
		return
	}
	if len(app.Stack) > 0 || app.LogOf != "" {
		app.Go(app.Page)
		return
	}
	if sc := app.scrollTop; sc != nil {
		sc.ScrollTo(0, 0, ui.Smooth)
	}
}

// tabsView is the phone's shell: the page shown, under the bar of tabs.
func (app *App) tabsView(c *ui.Context) {
	ui.Box(c).Fill().Children(func() {
		ui.Column(c.Key("main")).Fill().Background(app.pal.bg).Role(ui.RoleRegion).Label("内容").Children(func() {
			app.content(c)
		})
		app.tabBar(c)
	})
}

// tabBar floats the tabs over the bottom of the page, on glass: the
// search tab apart, at its end. The keyboard covers it, as it does the
// system's.
func (app *App) tabBar(c *ui.Context) {
	in := app.insets
	if in.bottom > keyboardAtLeast {
		return
	}
	cur := tabOf(app.Page)
	ui.Row(c.Key("tab-bar")).Absolute().Left(tabBarSide).Right(tabBarSide).Bottom(-sinkOf(in.bottom)).Height(tabBarH).Gap(10).Children(func() {
		bar := ui.Row(c).Grow(1).Padding(4).Radius(tabBarH/2).Material(glass.Glass{}).Shadow(0, 8, 24, -8, app.pal.shade).
			Role(ui.RoleTabList).Label("标签栏")
		bar.Children(func() {
			for i, t := range tabs {
				if !t.search {
					app.tabButton(c.Key(i), i, i == cur).Grow(1).Basis(0)
				}
			}
		})
		for i, t := range tabs {
			if t.search && app.HasCap(source.CapSearch) {
				app.tabButton(c.Key(i), i, i == cur).Width(tabBarH).Radius(tabBarH/2).
					Material(glass.Glass{}).Shadow(0, 8, 24, -8, app.pal.shade)
			}
		}
	})
}

// tabButton is the tab i, chosen or not: its symbol over its name, in the
// accent on a lighter capsule when chosen; the search tab its symbol only.
func (app *App) tabButton(c *ui.Context, i int, chosen bool) ui.Element {
	p := app.pal
	t := tabs[i]
	color := ternary(chosen, p.accent, p.text)
	b := ui.ButtonBase(c).Height(ternary[float32](t.search, tabBarH, tabBarH-8)).Radius(999).Center().
		Role(ui.RoleTab).Label(t.title).AccessSelected(chosen)
	if chosen && !t.search {
		b.Background(p.text.Alpha(0.07))
	}
	b.AnimatePose(ui.Pose{Scale: 1 - 0.06*boolf(b.Pressed())}, ui.Snappy)
	b.Children(func() {
		if t.search {
			sfIcon(c, t.symbol).Size(24).Color(color).AccessHidden(true)
			return
		}
		ui.Column(c).Gap(3).AlignItems(ui.Center).Children(func() {
			sfIcon(c, t.symbol).Size(24).Color(color).AccessHidden(true)
			ui.Text(c, t.title).FontSize(10).FontWeight(600).TextColor(color).SingleLine()
		})
	})
	if b.Clicked() {
		app.chooseTab(i)
	}
	return b
}

// homeTop leads a page of the source shown on a phone that does not
// scroll, as while it loads or fails: the bar, and homeHead under it.
// Elsewhere the sidebar holds the source and its pages.
func (app *App) homeTop(c *ui.Context) {
	if app.form != formTabs || app.Src == nil {
		return
	}
	app.pageBar(c, "", 0, false, nil, nil).Margin(-app.insets.top, 0, 0, 0)
	ui.Column(c).Padding(0, app.m().pagePad).Children(func() { app.homeHead(c, "") })
}

// homeHead is what heads the pages of the source on a phone, in place of
// their titles: the source, large, which opens the list of the others; its
// pages, as chips across, the one shown chosen; and what the page says of
// itself, note.
func (app *App) homeHead(c *ui.Context, note string) {
	p := app.pal
	m := app.m()
	ui.Column(c.Key("home-head")).Gap(6).Padding(0, 0, 14).Children(func() {
		app.sourceTitle(c)
		if len(app.Nav) > 1 {
			row := ui.ScrollHorizontal(c.Key("pages")).Scrollbars(false).Margin(0, -m.pagePad).Padding(0, m.pagePad)
			row.Children(func() {
				ui.Row(c).Gap(8).Role(ui.RoleTabList).Label("页面").FocusGroup(ui.Horizontal).Children(func() {
					for _, it := range app.Nav {
						on := it.ID == app.Page
						b := app.pageChip(c.Key(it.ID), it.Title, on).Role(ui.RoleTab).AccessSelected(on).Shrink(0)
						if b.Clicked() && !on {
							app.Go(it.ID)
						}
					}
				})
			})
		}
		if note != "" {
			ui.Text(c, note).FontSize(13).TextColor(p.muted).Margin(4, 0, 0)
		}
	})
}

// sourceTitle is the source shown as a page's large title: its icon, its
// name and a chevron, which open the list of the sources to switch to.
func (app *App) sourceTitle(c *ui.Context) {
	p := app.pal
	m := app.m()
	name := app.sourceName(app.Src)
	label := "片源：" + name
	if acct := app.Account(app.Src); acct != nil {
		label += "，已登录：" + acct.Name
	}
	if app.NeedsSetup(app.Src) {
		label += "，" + plugin.SetupMessage
	}
	b := ui.ButtonBase(c.Key("source")).MinHeight(m.hit).Gap(10).AlignItems(ui.Center).AlignSelf(ui.Start).MaxWidthPercent(100).
		Label(label).Description("切换片源")
	b.AnimatePose(ui.Pose{Scale: 1 - 0.02*boolf(b.Pressed())}, ui.Snappy)
	b.Children(func() {
		app.sourceIcon(c, app.Src.Info(), 32)
		ui.Text(c, name).FontSize(m.title).FontWeight(m.titleWeight).TextColor(p.text).SingleLine().Shrink(1)
		if app.NeedsSetup(app.Src) {
			ui.Box(c.Key("setup-dot")).Size(8, 8).Radius(4).Shrink(0).Background(p.accent)
		}
		ui.Icon(c, iconChevronDown).Size(20, 20).Shrink(0).TextColor(p.muted)
	})
	b.Menu(app.sourceMenu)
}
