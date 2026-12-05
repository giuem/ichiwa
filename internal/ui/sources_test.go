package ui

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
	"github.com/giuem/ichiwa/internal/source/sourcetest"
)

func namedSource(id, name string) *sourcetest.Source {
	return &sourcetest.Source{
		InfoData: source.Info{ID: id, Name: name},
		OnNavigation: func(context.Context) ([]source.NavItem, error) {
			return []source.NavItem{{ID: id + "-home", Title: "首页"}}, nil
		},
	}
}

// The switcher says which source shows and lists those on, with the way
// to manage them; choosing one switches to it.
func TestSourceSwitcher(t *testing.T) {
	a, b, off := namedSource("a", "甲片源"), namedSource("b", "乙片源"), namedSource("c", "丙片源")
	app := viewApp(t, lightPalette(), a, b, off)
	app.Lib.Off["c"] = true
	tt := ui.NewTester(app.sidebar, 220, 600)
	tt.Frame()
	if a := accessOf(t, tt, ui.RoleMenuButton, "片源：甲片源"); a.Description != "切换片源" {
		t.Errorf("the switcher: %+v", a)
	}
	if err := tt.Click("片源：甲片源"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Menu(); len(got) != 4 || got[0] != "甲片源" || got[1] != "乙片源" || got[3] != "管理片源…" {
		t.Fatalf("menu = %q", got)
	}
	if err := tt.ChooseMenuItem("乙片源"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.Src != source.Source(b) {
		t.Fatalf("shown %v", app.Src)
	}
	accessOf(t, tt, ui.RoleMenuButton, "片源：乙片源")
}

// With no source on, the sidebar and the page say how to add one.
func TestNoSourceGuides(t *testing.T) {
	app := viewApp(t, lightPalette())
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Column(c).Width(metricsOf[formDesktop].sidebar).Children(func() { app.sidebar(c) })
			ui.Column(c).Grow(1).Children(func() { app.content(c) })
		})
	}, 1100, 700)
	tt.Frame()
	accessOf(t, tt, ui.RoleButton, "添加片源")
	accessOf(t, tt, ui.RoleHeading, "还没有片源")
	if _, ok := tt.AccessByRole(ui.RoleButton, "搜索"); ok {
		t.Error("search shows without a source")
	}
	if err := tt.Click("管理片源"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.Page != core.PageSources {
		t.Fatalf("page = %q", app.Page)
	}
	accessOf(t, tt, ui.RoleHeading, "片源")
}

// With sources installed and all turned off, the guide says so: there is
// one to turn on, not to add.
func TestAllSourcesOffGuides(t *testing.T) {
	app := viewApp(t, lightPalette(), namedSource("a", "甲片源"))
	app.SetSourceOn("a", false)
	app.Go(core.PageHistory)
	app.Go("")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Column(c).Width(metricsOf[formDesktop].sidebar).Children(func() { app.sidebar(c) })
			ui.Column(c).Grow(1).Children(func() { app.content(c) })
		})
	}, 1100, 700)
	tt.Frame()
	accessOf(t, tt, ui.RoleButton, "打开片源")
	accessOf(t, tt, ui.RoleHeading, "没有打开的片源")
	if tt.HasText("还没有片源") || tt.HasText("添加片源") {
		t.Error("the guide asks to add a source with one installed")
	}
}

// The sources page turns a source off and on with a switch the keyboard
// and screen readers reach.
func TestSourcesPageSwitches(t *testing.T) {
	a, b := namedSource("a", "甲片源"), namedSource("b", "乙片源")
	app := viewApp(t, lightPalette(), a, b)
	app.Go(core.PageSources)
	tt := ui.NewTester(app.content, 900, 600)
	tt.Frame()
	sw := accessOf(t, tt, ui.RoleSwitch, "打开甲片源")
	if !sw.Checked {
		t.Fatal("a source on says it is off")
	}
	if err := tt.Click("打开甲片源"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.SourceOn("a") || app.Src != source.Source(b) {
		t.Fatalf("turned off: on %v, shown %v", app.SourceOn("a"), app.Src)
	}
	if sw := accessOf(t, tt, ui.RoleSwitch, "打开甲片源"); sw.Checked {
		t.Error("a source off says it is on")
	}
}

// Records of every source show together, each saying its source; one of
// a source turned off or not installed says it can't open, and opening it
// tells why and leads to the sources page.
func TestRecordsAcrossSources(t *testing.T) {
	a, b := namedSource("a", "甲片源"), namedSource("b", "乙片源")
	app := viewApp(t, lightPalette(), a, b)
	app.Lib.Off["b"] = true
	app.Lib.Progress("a", Card{Kind: source.CardMedia, ID: "1", Title: "甲剧"}, "e1", 0, 10, 30, 100)
	app.Lib.Progress("b", Card{Kind: source.CardMedia, ID: "2", Title: "乙剧"}, "e1", 0, 10, 30, 100)
	app.Lib.Progress("gone", Card{Kind: source.CardMedia, ID: "3", Title: "丙剧"}, "e1", 0, 10, 30, 100)
	at := time.Now() // as a coarse clock, as Windows', gives them
	for _, r := range app.Lib.History {
		r.Updated = at
	}
	app.Go(core.PageHistory)
	tt := ui.NewTester(app.view, 1100, 700)
	tt.Frame()
	if d := accessOf(t, tt, ui.RoleButton, "甲剧").Description; !strings.Contains(d, "甲片源") || strings.Contains(d, "不可用") {
		t.Errorf("甲剧 says %q", d)
	}
	if d := accessOf(t, tt, ui.RoleButton, "乙剧").Description; !strings.Contains(d, "乙片源，片源不可用") {
		t.Errorf("乙剧 says %q", d)
	}
	if d := accessOf(t, tt, ui.RoleButton, "丙剧").Description; !strings.Contains(d, "gone，片源不可用") {
		t.Errorf("丙剧 says %q", d)
	}
	if err := tt.Click("乙剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if app.Watch != nil || app.Unavailable == nil || !app.Unavailable.Installed {
		t.Fatalf("watch %v, unavailable %+v", app.Watch, app.Unavailable)
	}
	accessOf(t, tt, ui.RoleHeading, "片源不可用")
	if err := tt.Click("管理片源"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if app.Page != core.PageSources || app.Unavailable != nil {
		t.Fatalf("page %q, unavailable %+v", app.Page, app.Unavailable)
	}

	// A source not installed says so, and promises nothing it can't do.
	app.Go(core.PageHistory)
	tt.Frame()
	if err := tt.Click("丙剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	said := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(said, "没有安装") || strings.Contains(said, "装上以后") {
		t.Errorf("the dialog says %q", said)
	}
}

// A plugin's log opens from its card's menu on the sources page and goes
// back; a source that is no plugin has none.
func TestSourcesPageLogs(t *testing.T) {
	p, err := plugin.Open(filepath.Join("..", "plugin", "testdata", "example"), plugin.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Navigation(context.Background()); err != nil { // something to log
		t.Fatal(err)
	}
	other := namedSource("hongguo", "红果短剧")
	app := viewApp(t, lightPalette(), other, p)
	app.Go(core.PageSources)
	tt := ui.NewTester(app.content, 1000, 700)
	tt.Frame()
	if err := tt.Click("红果短剧的更多操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Menu(); len(got) != 0 {
		t.Errorf("a source that is no plugin, not installed, has a menu of %q", got)
	}
	tt.CloseMenu()
	if err := tt.Click("示例片源的更多操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("日志"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	accessOf(t, tt, ui.RoleHeading, "示例片源的日志")
	if lines, _ := app.LogLines("example", 10); len(lines) == 0 {
		t.Fatal("no lines")
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.LogOf != "" {
		t.Fatal("back left the log open")
	}
	accessOf(t, tt, ui.RoleHeading, "片源")

	// The Back key (a mouse's side button, a swipe on macOS) leaves it too.
	app.LogOf = "example"
	tt.Frame()
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if app.LogOf != "" {
		t.Fatal("the Back key left the log open")
	}
}

// A source's icon is the one it has now: a plugin that stood in for
// another of its id leaves its icon with it.
func TestSourceIconFollowsSource(t *testing.T) {
	app := viewApp(t, lightPalette())
	info := source.Info{ID: "hongguo", Name: "红果", Icon: logoPNG}
	tt := ui.NewTester(func(c *ui.Context) { app.sourceIcon(c, info, 28) }, 100, 100)
	tt.Frame()
	if tt.HasText("红") {
		t.Fatal("an icon that decodes shows the letter")
	}
	info.Icon = nil
	tt.Frame()
	if !tt.HasText("红") {
		t.Error("the source without an icon shows the icon of the one before")
	}
}

// Records of two sources with the same ID are two cards, each opening its
// own (§3: a record is its source's and its ID).
func TestRecordsOfSameIDApart(t *testing.T) {
	a, b := namedSource("a", "甲片源"), namedSource("b", "乙片源")
	app := viewApp(t, lightPalette(), a, b)
	app.Lib.Progress("a", Card{Kind: source.CardMedia, ID: "1", Title: "甲剧"}, "e1", 0, 10, 30, 100)
	app.Lib.Progress("b", Card{Kind: source.CardMedia, ID: "1", Title: "乙剧"}, "e1", 0, 10, 30, 100)
	app.Lib.ToggleFollow("a", Card{Kind: source.CardMedia, ID: "1", Title: "甲剧"})
	app.Lib.ToggleFollow("b", Card{Kind: source.CardMedia, ID: "1", Title: "乙剧"})
	for page, draw := range map[string]func(*ui.Context){"history": app.historyPage, "follows": app.followsPage} {
		tt := ui.NewTester(draw, 1100, 700)
		tt.Frame()
		if err := tt.Click("乙剧"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if app.Watch == nil || app.Watch.SourceID != "b" {
			t.Fatalf("%s: opened %+v", page, app.Watch)
		}
		app.CloseWatch()
	}
}

// The lines of an entry of several keep its level; a line of a log
// written otherwise shows whole.
func TestParseLog(t *testing.T) {
	got := parseLog([]string{
		"12:00:01.250 [error] 请求失败",
		"  at fetch (index.js:3)",
		"12:00:02.000 [info] 好了",
		"no prefix",
	})
	want := []logLine{
		{time: "12:00:01.250", level: "error", text: "请求失败"},
		{level: "error", text: "  at fetch (index.js:3)", more: true},
		{time: "12:00:02.000", level: "info", text: "好了"},
		{level: "info", text: "no prefix", more: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
}
