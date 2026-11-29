package ui

import (
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// The sources page (docs/plugin-design.md §14): its title with the parts
// Installed and Discover and the + menu, the card of each plugin
// installed with its permissions and settings, and the plugins of the
// index to install.

// sourcesState is what the sources page keeps of its own.
type sourcesState struct {
	// query is what is typed in Discover's search.
	query string
	// drafts are the values of the settings as typed, by plugin and
	// key (settingKey); editing are those that have the focus, built
	// those built in this frame, errs why a value was not saved, and
	// shown the passwords shown.
	drafts  map[string]*string
	editing map[string]draftOf
	built   map[string]bool
	errs    map[string]string
	shown   map[string]bool
	// hosts are the plugins whose hosts are all listed.
	hosts map[string]bool
	// devOpen shows the dialog of the developer mode.
	devOpen bool
	// repoShown tells the dialog of a repository showed in the last
	// frame, to tell it closed.
	repoShown bool
}

// tileSize is the size of the icon at the start of a plugin's card.
const tileSize = 40

// cardMaxW is how wide the cards of the plugins installed get.
const cardMaxW = 820

// sourcesPage manages the sources: the plugins installed, and those of
// the index to install.
func (app *App) sourcesPage(c *ui.Context) {
	if app.LogOf != "" {
		app.logPage(c, app.LogOf)
		return
	}
	p := app.pal
	st := &app.Plugins
	app.tell(c, "片源")
	bar := c.TitleBar()
	ui.Row(c).Padding(max(bar.Height, 28)+10, pagePad, 14, pagePad).Gap(12).AlignItems(ui.Center).Wrap().DragWindow().Children(func() {
		ui.Text(c, "片源").FontSize(28).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(1).Grow(1)
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			tab := st.Tab
			if ui.Segmented(c.Key("tab"), &tab, "已安装", "发现").Label("显示").Changed() {
				app.SetTab(tab)
			}
			app.addMenu(c)
		})
	})
	app.sourcesStatus(c)
	ui.Scroll(c.Key("sources-"+itoa(st.Tab))).Grow(1).Padding(4, pagePad, 28).Children(func() {
		if st.Tab == core.TabDiscover {
			app.discoverTab(c)
		} else {
			app.installedTab(c)
		}
	})
}

// addMenu is the + by the title: the ways to add a source, and the
// developer mode.
func (app *App) addMenu(c *ui.Context) {
	st := &app.Plugins
	b := iconButton(c.Key("add"), iconPlus, 18, app.pal.muted, "添加片源")
	b.Menu(func(m *ui.Menu) {
		if m.Item("从 GitHub 安装…").Disabled(st.Busy()).Chosen() {
			app.askRepo()
		}
		if m.Item("从文件夹安装…").Disabled(st.Busy()).Chosen() {
			app.pickLocalFolder()
		}
		if m.Item("从 zip 安装…").Disabled(st.Busy()).Chosen() {
			app.pickLocalZip()
		}
		m.Separator()
		if m.Item("开发者模式…").Chosen() {
			app.src.devOpen = true
		}
	})
}

// askRepo opens the dialog that installs from a repository.
func (app *App) askRepo() {
	st := &app.Plugins
	st.RepoOpen = true
	if st.Preparing == "" {
		st.PrepareErr = ""
	}
}

// sourcesStatus tells, under the title, how checking a plugin goes that
// no dialog shows: one from this computer, or one of the index.
func (app *App) sourcesStatus(c *ui.Context) {
	p := app.pal
	st := &app.Plugins
	text, alert := "", false
	switch {
	case st.LocalBusy != "":
		text = "正在检查 " + st.LocalBusy + "…"
	case st.LocalErr != "":
		text, alert = "没装上："+st.LocalErr, true
	case st.RepoOpen || st.Offer != nil:
	case st.Preparing != "":
		text = "正在检查 " + st.Preparing + "…"
	case st.PrepareErr != "":
		text, alert = "没装上："+st.PrepareErr, true
	}
	if text == "" {
		return
	}
	ui.Box(c).Padding(0, pagePad, 10).Children(func() {
		row := ui.Row(c.Key("status")).Gap(8).Padding(8, 8, 8, 12).Radius(10).AlignItems(ui.Center).MaxWidth(cardMaxW).
			Background(ternary(alert, p.accent.Alpha(0.1), p.surface))
		row.Children(func() {
			t := ui.Text(c, text).FontSize(12.5).TextColor(p.text).Grow(1).Shrink(1).MinWidth(0)
			if !alert {
				t.Role(ui.RoleStatus)
				return
			}
			t.Role(ui.RoleAlert)
			iconButton(c.Key("dismiss"), iconX, 12, p.muted, "知道了").OnClick(func() { st.LocalErr, st.PrepareErr = "", "" })
		})
	})
}

// installedTab is a card of each plugin installed, in the switcher's
// order, the developer mode's first; then those that did not load.
func (app *App) installedTab(c *ui.Context) {
	p := app.pal
	st := &app.Plugins
	ui.Column(c.Key("installed")).Gap(12).MaxWidth(cardMaxW).Children(func() {
		if st.StoreErr != "" {
			app.note(c, st.StoreErr).Role(ui.RoleAlert)
		}
		recs := app.InstalledList()
		all := app.Sources.All()
		if len(recs) > 0 || len(all) > 0 {
			ui.Row(c).GapX(12).GapY(8).AlignItems(ui.Center).Wrap().Margin(0, 0, 2).Children(func() {
				ui.Text(c, "打开的片源会出现在侧栏顶部，可以随时切换。").FontSize(12.5).TextColor(p.muted).Grow(1).Shrink(1).MinWidth(200)
				if len(recs) > 0 {
					app.secondary(c.Key("check"), iconRefresh, ternary(st.Checking, "正在检查…", "检查更新")).
						Disabled(st.Checking).OnClick(func() { app.CheckUpdates(true) })
				}
			})
		}
		if app.Dev.Plugin != nil {
			app.sourceCard(c.Key("dev"), app.Dev.Plugin)
		} else if app.Dev.Dir != "" {
			app.devFailedCard(c.Key("dev"))
		}
		for _, s := range all {
			if !app.DevSource(s) {
				app.sourceCard(c.Key("src-"+s.Info().ID), s)
			}
		}
		// Installed, but not loaded, or loaded behind the developer
		// mode's plugin of the same id.
		for _, rec := range recs {
			if !app.InstalledShown(rec.ID) {
				app.brokenCard(c.Key("broken-"+rec.ID), rec)
			}
		}
		if len(all) == 0 && len(recs) == 0 && app.Dev.Dir == "" {
			ui.Column(c).Gap(12).Padding(48, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "还没有安装片源").FontSize(14).FontWeight(600).TextColor(p.text)
				ui.Text(c, "在“发现”里找一个装上，或者用右上角的 + 从 GitHub、本机安装。").FontSize(12.5).TextColor(p.muted).TextAlign(ui.Center)
				app.primary(c.Key("discover"), nil, "去发现").OnClick(func() { app.SetTab(core.TabDiscover) })
			})
		}
	})
}

// cardNote is a line a card says of its plugin; alert ones are in the
// accent, by a dot of it.
type cardNote struct {
	text  string
	alert bool
}

// pluginCard is a plugin's card: in its head, its icon, what is said of
// it and its controls at the end, which go to a line of their own when
// they leave it too little room; under a hairline, body, if there is
// one, lined up with what is said. One turned off fades, but for its
// controls. The one marked is ringed in the accent, and scrolled to as it
// first shows, unless reveal leaves that to a part of its body.
func (app *App) pluginCard(c *ui.Context, marked bool, name string, on, reveal bool, tile, about, controls, body func()) {
	p := app.pal
	st := &app.Plugins
	fade := ternary[float32](on, 1, 0.5)
	card := ui.Column(c).Radius(14).Background(p.bg).Role(ui.RoleGroup).Label(name)
	ring := card.AnimateTo("marked", boolf(marked), ui.Animation{Duration: 240 * time.Millisecond})
	card.Border(1, p.hairline.Mix(p.accent, ring)).
		Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.04)).
		Shadow(0, 0, 0, 3*ring, p.accent.Alpha(0.2*ring))
	if marked && reveal && st.Reveal {
		st.Reveal = false
		// Its start in view: a card taller than the page shows its head.
		card.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart, Animation: &ui.Smooth})
	}
	inner := app.cardInner(c)
	// In a narrow window the body takes the width of the card.
	narrow := inner < 360
	card.Children(func() {
		ui.Row(c).Padding(14, 16).GapX(12).GapY(8).AlignItems(ui.Center).Wrap().MinHeight(tileSize + 28).Children(func() {
			ui.Box(c).Shrink(0).Opacity(fade).Children(tile)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(min(220, inner-tileSize-12)).Gap(3).Opacity(fade).Children(about)
			// As wide as its controls (no Grow: that would start it from
			// nothing), at the end of its line, beside what is said or on
			// a line of its own; there, too narrow, its controls wrap.
			ui.Row(c).Gap(6).AlignItems(ui.Center).Justify(ui.End).Wrap().Shrink(1).MarginStart(ui.Auto).Children(controls)
		})
		if body == nil {
			return
		}
		ui.Box(c).Height(1).Background(p.hairline)
		ui.Column(c).Padding(14, 16, 16, ternary[float32](narrow, 16, 16+tileSize+12)).Gap(14).Children(body)
	})
}

// cardInner is how wide the inside of a card is.
func (app *App) cardInner(c *ui.Context) float32 {
	return min(app.contentWidth(c), cardMaxW) - 32
}

// cardAbout is what a card says of its plugin: its name and version,
// with a badge; where it comes from, a link to its repository, and who
// is signed in; and its notes.
func (app *App) cardAbout(c *ui.Context, name, version, badge, from, fromTail, repo, signedIn string, notes []cardNote) {
	p := app.pal
	// The version and the badge go under a name they leave no room for.
	ui.Row(c).GapX(6).GapY(2).AlignItems(ui.Center).Wrap().MinWidth(0).Children(func() {
		fullTip(c, ui.Text(c, name).FontSize(14.5).FontWeight(600).TextColor(p.text).MaxLines(2).Shrink(1).MinWidth(min(64, float32(len([]rune(name)))*15)), name)
		if version != "" {
			ui.Text(c, version).FontSize(12).TextColor(p.faint).SingleLine().Shrink(0)
		}
		if badge != "" {
			ui.Text(c, badge).FontSize(11).FontWeight(600).TextColor(p.accent).Padding(1, 6).Radius(5).Background(p.accent.Alpha(0.12)).Shrink(0)
		}
	})
	if from != "" || signedIn != "" {
		ui.Row(c).MinWidth(0).Children(func() {
			// A folder's path gives way in its middle: its last name,
			// fromTail, stays whole.
			if fromTail != "" {
				ui.Text(c, from).FontSize(12).TextColor(p.muted).SingleLine().Shrink(1).MinWidth(0)
				ui.Text(c, fromTail).FontSize(12).TextColor(p.muted).SingleLine().Shrink(0)
				return
			}
			switch {
			case repo != "":
				l := ui.Link(c, from, repoURL(repo)).FontSize(12).TextColor(p.muted).SingleLine().Shrink(1).MinWidth(0)
				tooltip(c, l, "在浏览器里打开仓库")
			case from != "":
				ui.Text(c, from).FontSize(12).TextColor(p.muted).SingleLine().Shrink(1).MinWidth(0)
			}
			if signedIn != "" {
				ui.Text(c, ternary(from != "", " · ", "")+signedIn).FontSize(12).TextColor(p.muted).SingleLine().Shrink(1).MinWidth(0)
			}
		})
	}
	for i, n := range notes {
		color := ternary(n.alert, p.accent, p.muted)
		ui.Row(c.Key(i)).Gap(6).AlignItems(ui.Start).Margin(2, 0, 0).Children(func() {
			if n.alert {
				ui.Box(c).Size(6, 6).Radius(3).Background(p.accent).Margin(5, 0, 0).Shrink(0)
			}
			ui.Text(c, n.text).FontSize(12).TextColor(color).LineHeight(1.4).Shrink(1).MinWidth(0).MaxLines(3).
				Role(ternary(n.alert, ui.RoleAlert, ui.RoleStatus))
		})
	}
}

// repoURL is the page of a repository on GitHub.
func repoURL(repo string) string { return "https://github.com/" + repo }

// ownerAvatar is the picture of the owner of a repository on GitHub;
// "" leaves the letter, as in the tests, which reach no network.
var ownerAvatar = func(repo string) string {
	owner, _, _ := strings.Cut(repo, "/")
	if owner == "" {
		return ""
	}
	return "https://github.com/" + url.PathEscape(owner) + ".png?size=120"
}

// pluginTile is the icon of a plugin: its own; or, of one from a
// repository, its owner's picture fading in over the letter, which stays
// where there is none or it does not load.
func (app *App) pluginTile(c *ui.Context, info source.Info, repo string, size float32) {
	if len(info.Icon) > 0 || repo == "" {
		app.sourceIcon(c, info, size)
		return
	}
	app.pictureTile(c, info, ownerAvatar(repo), size)
}

// pictureTile is the picture at u fading in over the letter of info.
func (app *App) pictureTile(c *ui.Context, info source.Info, u string, size float32) {
	var bmp *ui.Bitmap
	if u != "" && app.posters != nil {
		bmp = app.posters.GetSized("", u, float64(size*3))
	}
	box := ui.Box(c).Size(size, size).Shrink(0).Radius(size * 0.28).Clip().AccessHidden(true)
	in := artIn(box, bmp)
	box.Children(func() {
		if in < 1 {
			monogram(c, info.Name, info.ID, size)
		}
		if bmp != nil {
			ui.Image(c, bmp).Absolute().Left(0).Top(0).Size(size, size).Fit(ui.Cover).Opacity(in)
		}
	})
}

// sourceCard is the card of a source loaded: a plugin installed, or the
// developer mode's.
func (app *App) sourceCard(c *ui.Context, s source.Source) {
	st := &app.Plugins
	info := s.Info()
	id := info.ID
	dev := app.DevSource(s)
	rec, installed := app.Installed(id)
	installed = installed && app.IsInstalled(s)
	on := app.SourceOn(id)
	plug, _ := s.(*plugin.Plugin)
	from, fromTail, repo, badge := "", "", "", ""
	switch {
	case dev:
		from, fromTail = app.devFrom()
		badge = "开发者模式"
	case installed:
		from, repo = rec.From(), rec.Repo
	}
	if app.Src == s && badge == "" {
		badge = "正在浏览"
	}
	// Who is signed in, after where it comes from (§14).
	var acct *source.Account
	if on && !app.NeedsSetup(s) {
		acct = app.Account(s)
	}
	signedIn := ""
	if acct != nil {
		signedIn = "已登录：" + acct.Name
	}
	marked := st.Marked == id && st.MarkedDev == dev
	var notes []cardNote
	if on && app.NeedsSetup(s) {
		notes = append(notes, cardNote{plugin.SetupMessage, true})
	}
	if installed {
		notes = append(notes, app.updateNotes(id)...)
	}
	var body func()
	// The first required setting not filled in takes the focus, once,
	// when the settings were asked for, and is scrolled to.
	focus := ""
	if on && plug != nil {
		if marked && st.FocusSetup {
			// Asked once: a setting emptied later takes no focus.
			st.FocusSetup = false
			if missing := plug.MissingSettings(); len(missing) > 0 {
				focus = missing[0].Key
			}
		}
		body = func() { app.cardBody(c, id, plug, focus) }
	}
	app.pluginCard(c, marked, info.Name, on, focus == "", func() {
		app.pluginTile(c, info, repo, tileSize)
	}, func() {
		app.cardAbout(c, info.Name, info.Version, badge, from, fromTail, repo, signedIn, notes)
	}, func() {
		if installed && st.Updates[id] != nil && !st.Blocked[id] {
			v := st.Updates[id].Manifest().Version
			pillButton(c.Key("update"), nil, "更新到 "+v, app.pal.accent.Alpha(0.12), app.pal.accent).
				Label("把" + info.Name + "更新到 " + v).Disabled(st.Busy()).OnClick(func() { app.ConfirmUpdate(id) })
		}
		// Neither until the source said who is signed in.
		if on && core.CanSignIn(s) && !app.NeedsSetup(s) && app.AccountKnown(s) {
			if acct != nil {
				app.secondary(c.Key("signout"), nil, "退出登录").Label("退出" + info.Name + "的登录").OnClick(func() { app.SignOut(id) })
			} else {
				app.primary(c.Key("signin"), nil, "登录").Label("登录" + info.Name).OnClick(func() { app.SignIn(id) })
			}
		}
		app.cardMenu(c, info.Name, func(m *ui.Menu) {
			if installed {
				app.checkItem(m, rec)
			}
			if core.HasLog(s) && m.Item("日志").Chosen() {
				app.LogOf = id
			}
			switch {
			case dev:
				app.revealItem(m, app.Dev.Dir)
				app.devItems(m)
			case installed:
				app.revealItem(m, app.PackagePath(id))
				m.Separator()
				if m.Item("卸载…").Disabled(st.Installing).Chosen() {
					app.askUninstall(id)
				}
			}
		})
		ui.Switch(c.Key("on"), &on).Label("打开" + info.Name).OnClick(func() {
			app.SetSourceOn(id, on)
			app.Toast = ternary(on, "已打开"+info.Name, "已关闭"+info.Name)
		})
	}, body)
}

// updateNotes are what a card of an installed plugin says of its
// updates: taken off the index, one waiting for the user, one that
// failed, or how checking it went.
func (app *App) updateNotes(id string) []cardNote {
	st := &app.Plugins
	var notes []cardNote
	switch {
	case st.Blocked[id]:
		notes = append(notes, cardNote{"已被移出插件列表，建议卸载", true})
	case st.Updates[id] != nil:
		notes = append(notes, cardNote{"新版本 " + st.Updates[id].Manifest().Version + " 要的权限更多，确认后才更新", true})
	}
	if msg := st.UpdateErr[id]; msg != "" {
		notes = append(notes, cardNote{"更新失败：" + msg, true})
	}
	switch st.Check[id] {
	case core.CheckBusy:
		notes = append(notes, cardNote{"正在检查…", false})
	case core.CheckLatest:
		notes = append(notes, cardNote{"已是最新", false})
	case core.CheckFailed:
		notes = append(notes, cardNote{"检查失败", true})
	}
	return notes
}

// cardMenu is the ⋯ of a card: what else can be done with its plugin.
func (app *App) cardMenu(c *ui.Context, name string, build func(m *ui.Menu)) {
	b := iconButton(c.Key("more"), iconMore, 18, app.pal.muted, "更多").Label(name + "的更多操作")
	b.Menu(build)
}

// checkItem looks for an update of the plugin of rec, one from a
// repository.
func (app *App) checkItem(m *ui.Menu, rec plugin.Installed) {
	st := &app.Plugins
	if rec.Local() {
		return
	}
	busy := st.Checking || st.Check[rec.ID] == core.CheckBusy || st.Blocked[rec.ID]
	if m.Item("检查更新").Disabled(busy).Chosen() {
		app.CheckUpdate(rec.ID)
	}
}

// revealItem shows path in the file manager.
func (app *App) revealItem(m *ui.Menu, path string) {
	if path == "" {
		return
	}
	if m.Item(revealLabel()).Chosen() {
		mygo.Shell.ShowItemInFolder(path)
	}
}

// revealLabel is what the file manager is called here.
func revealLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "在访达中显示"
	case "windows":
		return "在资源管理器中显示"
	}
	return "在文件夹中显示"
}

// devItems are the developer mode's own: reload, and close it.
func (app *App) devItems(m *ui.Menu) {
	if m.Item("重新加载").Chosen() {
		app.ReloadDev()
	}
	if m.Item("开发者模式…").Chosen() {
		app.src.devOpen = true
	}
	m.Separator()
	if m.Item("关闭开发者模式").Chosen() {
		app.closeDev()
	}
}

// closeDev leaves the developer mode.
func (app *App) closeDev() {
	app.UnloadDev()
	app.SaveDevSettings()
}

// devFailedCard is the developer mode's folder that does not load: why,
// and the ways to load it again or leave.
func (app *App) devFailedCard(c *ui.Context) {
	p := app.pal
	name := plugin.CleanText(filepath.Base(app.Dev.Dir), 64)
	app.pluginCard(c, false, name, true, false, func() {
		monogram(c, name, app.Dev.Dir, tileSize)
	}, func() {
		from, tail := app.devFrom()
		app.cardAbout(c, name, "", "开发者模式", from, tail, "", "", []cardNote{{"加载失败", true}})
	}, func() {
		app.cardMenu(c, name, func(m *ui.Menu) {
			app.revealItem(m, app.Dev.Dir)
			app.devItems(m)
		})
	}, func() {
		ui.Text(c, plugin.CleanText(app.Dev.Err, 600)).FontSize(12.5).TextColor(p.text).LineHeight(1.5).Selectable()
	})
}

// devFrom is where the developer mode's plugin comes from, cleaned: "来自"
// and the folder its folder is in, which gives way at its end as the
// card narrows, and the folder's own name, which shows whole.
func (app *App) devFrom() (from, tail string) {
	dir, name := filepath.Split(filepath.Clean(app.Dev.Dir))
	return "来自 " + plugin.CleanText(dir, 1024), plugin.CleanText(name, 128)
}

// brokenCard is a plugin installed that does not show: one that does
// not load, and why, with the way to install it again; or one the
// developer mode's plugin of its id stands in for.
func (app *App) brokenCard(c *ui.Context, rec plugin.Installed) {
	p := app.pal
	st := &app.Plugins
	id := rec.ID
	loaded := app.InstalledSource(id) != nil
	name := id
	if loaded {
		name = app.SourceName(id)
	}
	info := source.Info{ID: id, Name: name}
	notes := app.updateNotes(id)
	if !loaded {
		notes = append([]cardNote{{"加载失败", true}}, notes...)
	}
	// One that did not load does not fade: what it says is to be read.
	// One behind the developer mode's is not in use, and fades.
	marked := st.Marked == id && !st.MarkedDev
	app.pluginCard(c, marked, name, !loaded, true, func() {
		app.pluginTile(c, info, rec.Repo, tileSize)
	}, func() {
		app.cardAbout(c, name, rec.Version, "", rec.From(), "", rec.Repo, "", notes)
	}, func() {
		app.cardMenu(c, name, func(m *ui.Menu) {
			if loaded {
				app.checkItem(m, rec)
			}
			if !loaded && !st.Blocked[id] && !rec.Local() && m.Item("重新安装").Disabled(st.Busy()).Chosen() {
				app.PrepareInstall(rec.Repo)
			}
			app.revealItem(m, app.PackagePath(id))
			m.Separator()
			if m.Item("卸载…").Disabled(st.Installing).Chosen() {
				app.askUninstall(id)
			}
		})
	}, func() {
		if loaded {
			ui.Text(c, "开发者模式正在用同一个片源，这一个暂时不用。").FontSize(12.5).TextColor(p.muted)
			return
		}
		ui.Text(c, st.LoadErr[id]).FontSize(12.5).TextColor(p.text).LineHeight(1.5).Selectable()
	})
}

// cardBody is what a card of a plugin turned on shows under its head:
// what it may reach, and its settings; focus is the key of the setting
// that takes the focus.
func (app *App) cardBody(c *ui.Context, id string, plug *plugin.Plugin, focus string) {
	m := plug.Manifest()
	app.permissionLine(c.Key("perms"), id, m)
	if len(m.Settings) == 0 {
		return
	}
	ui.Grid(c.Key("settings")).Columns(app.settingColumns(c)).GapX(24).GapY(16).Children(func() {
		for _, s := range m.Settings {
			app.settingField(c.Key("set-"+s.Key), id, s, s.Key == focus)
		}
	})
}

// permissionLine says what a plugin may reach: up to 3 of its hosts,
// all of them once clicked; any website; the user's server.
func (app *App) permissionLine(c *ui.Context, id string, m *plugin.Manifest) {
	p := app.pal
	hosts := m.Hosts()
	text := ""
	more := len(hosts) > 3 && !m.AnyHost()
	switch {
	case m.AnyHost():
		text = "可以访问任何网站"
	case more && !app.src.hosts[id]:
		text = fmt.Sprintf("可以访问 %s 等 %d 个网站", strings.Join(hosts[:3], "、"), len(hosts))
	case len(hosts) > 0:
		text = "可以访问 " + strings.Join(hosts, "、")
	}
	if len(m.UserServers()) > 0 {
		text = joinNonEmpty(text, ternary(text == "", "会", "还会")+"访问你在设置里填的服务器")
	}
	if text == "" {
		text = "不访问网络"
	}
	line := func() {
		ui.Icon(c, iconGlobe).Size(14, 14).TextColor(p.muted).Shrink(0).Margin(2, 0, 0)
		ui.Text(c, text).FontSize(12.5).TextColor(p.muted).LineHeight(1.4).Shrink(1).MinWidth(0)
	}
	if !more {
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(line)
		return
	}
	open := app.src.hosts[id]
	b := ui.ButtonBase(c).Gap(8).AlignItems(ui.Start).Justify(ui.Start).Radius(6).Label(text).
		Description(ternary(open, "收起", "显示全部网站")).Expanded(open)
	b.Children(line)
	if b.Clicked() {
		if app.src.hosts == nil {
			app.src.hosts = map[string]bool{}
		}
		app.src.hosts[id] = !open
	}
}

// settingColumns is how many of a plugin's settings fit side by side in
// its card.
func (app *App) settingColumns(c *ui.Context) int {
	inner := min(app.contentWidth(c), cardMaxW) - (16 + tileSize + 12 + 16)
	if inner >= 2*240+24 {
		return 2
	}
	return 1
}

// settingKey is the key of a setting of the plugin id among the page's.
func settingKey(id, key string) string { return id + "\x00" + key }

// settingField is a setting of the plugin id: its label, its control,
// its help and why a value was not kept. focus gives it the focus, and
// scrolls to it.
func (app *App) settingField(c *ui.Context, id string, s plugin.Setting, focus bool) {
	p := app.pal
	k := settingKey(id, s.Key)
	cur := app.Setting(id, s.Key)
	ui.Column(c).Gap(6).MinWidth(0).Children(func() {
		var control ui.Element
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinHeight(20).Children(func() {
			ui.Text(c, s.Label).FontSize(12.5).FontWeight(600).TextColor(p.text).Shrink(1).MinWidth(0)
			if s.Required {
				ui.Text(c, "必填").FontSize(11).TextColor(p.faint).Shrink(0)
			}
			switch s.Type {
			case plugin.SettingBoolean:
				ui.Spacer(c)
				on := cur == "true"
				control = ui.Switch(c.Key("switch"), &on).Label(s.Label).OnClick(func() { app.saveSetting(id, s, ternary(on, "true", "false")) })
			case plugin.SettingPassword:
				// Shown on the label's line, to leave the field its width.
				ui.Spacer(c)
				shown := app.src.shown[k]
				b := ui.ButtonBase(c.Key("show")).Padding(0, 4).Radius(4).Label(ternary(shown, "隐藏", "显示") + s.Label)
				b.Children(func() {
					ui.Text(c, ternary(shown, "隐藏", "显示")).FontSize(12).TextColor(ternary(b.Hovered(), p.text, p.accent))
				})
				if b.Clicked() {
					if app.src.shown == nil {
						app.src.shown = map[string]bool{}
					}
					app.src.shown[k] = !shown
				}
			}
		})
		switch s.Type {
		case plugin.SettingBoolean:
		case plugin.SettingSelect:
			control = app.selectSetting(c, id, s, cur)
		default:
			control = app.textSetting(c, id, s, cur)
		}
		if s.Help != "" {
			control.Description(s.Help)
		}
		if focus {
			control.Focus()
			control.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &ui.Smooth})
			app.Plugins.FocusSetup, app.Plugins.Reveal = false, false
		}
		if s.Help != "" || s.Link != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Baseline).Wrap().Children(func() {
				if s.Help != "" {
					ui.Text(c, s.Help).FontSize(12).TextColor(p.muted).LineHeight(1.4).Shrink(1).MinWidth(0).AccessHidden(true)
				}
				if s.Link != "" {
					l := ui.Link(c, "获取", s.Link).FontSize(12).TextColor(p.accent).Label("获取" + s.Label)
					tooltip(c, l, "在浏览器里打开 "+linkHost(s.Link))
				}
			})
		}
		if msg := app.src.errs[k]; msg != "" {
			control.ErrorMessage(ui.Text(c, msg).FontSize(12).TextColor(p.accent).Role(ui.RoleAlert))
		}
	})
}

// linkHost is the host of a link, as its tooltip says where it goes.
func linkHost(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return ""
}

// draftOf is what is known of a setting being typed in, to keep it
// when its field goes without the focus leaving it.
type draftOf struct {
	id string
	s  plugin.Setting
}

// textSetting is the field of a text, url or password setting: what is
// typed is kept as Enter is pressed, the focus leaves it, or the field
// goes, as the page is left (keepDrafts).
func (app *App) textSetting(c *ui.Context, id string, s plugin.Setting, cur string) ui.Element {
	st := &app.src
	k := settingKey(id, s.Key)
	if st.drafts == nil {
		st.drafts, st.editing, st.errs = map[string]*string{}, map[string]draftOf{}, map[string]string{}
		st.built = map[string]bool{}
	}
	d := st.drafts[k]
	if d == nil {
		d = new(string)
		st.drafts[k] = d
	}
	// Not being typed in, it shows the value kept, which another may
	// have changed; but not over a value that was not kept, to fix.
	_, editing := st.editing[k]
	if !editing && st.errs[k] == "" {
		*d = cur
	}
	in := ui.TextInput(c.Key("input"), d).Label(s.Label).Placeholder(s.Placeholder).MinWidth(0).
		Invalid(st.errs[k] != "")
	if s.Type == plugin.SettingPassword && !st.shown[settingKey(id, s.Key)] {
		in.Password()
	}
	if in.Submitted() || in.FocusLeft() {
		app.saveSetting(id, s, *d)
	}
	st.built[k] = true
	if in.Focused() {
		st.editing[k] = draftOf{id, s}
	} else {
		delete(st.editing, k)
	}
	return in
}

// keepDrafts keeps what was typed in a setting whose field went in this
// frame with the focus, as the page left for another (⌘F, the menu
// bar's search) or the plugin's card closed; and hides the passwords
// shown once the page is left. It runs at the end of every frame.
func (app *App) keepDrafts() {
	st := &app.src
	for k, f := range st.editing {
		if st.built[k] {
			continue
		}
		delete(st.editing, k)
		if d := st.drafts[k]; d != nil {
			app.saveSetting(f.id, f.s, *d)
			// Its field gone, what went wrong is told otherwise.
			if msg := st.errs[k]; msg != "" {
				app.Toast = f.s.Label + "没有保存：" + strings.TrimPrefix(msg, "没保存上：")
			}
		}
	}
	clear(st.built)
	if app.Page != core.PageSources || app.LogOf != "" || app.Watch != nil || app.Plugins.Tab != core.TabInstalled {
		clear(st.shown)
	}
}

// forgetDrafts drops what the page keeps of the settings of the plugin
// id, uninstalled.
func (app *App) forgetDrafts(id string) {
	st := &app.src
	prefix := settingKey(id, "")
	dropPrefix(st.drafts, prefix)
	dropPrefix(st.errs, prefix)
	dropPrefix(st.shown, prefix)
	dropPrefix(st.editing, prefix)
}

// dropPrefix takes out of m the keys that start with prefix.
func dropPrefix[V any](m map[string]V, prefix string) {
	maps.DeleteFunc(m, func(k string, _ V) bool { return strings.HasPrefix(k, prefix) })
}

// selectSetting is the menu of a select setting, kept as it is chosen.
func (app *App) selectSetting(c *ui.Context, id string, s plugin.Setting, cur string) ui.Element {
	// "Nothing chosen" is a choice, but for a required setting once one
	// is, or among options that have one for no value. It is not named
	// as an option is.
	none := "未选择"
	for slices.ContainsFunc(s.Options, func(o plugin.SettingOption) bool { return o.Label == none }) {
		none = "（" + none + "）"
	}
	var labels []string
	chosen := none
	if (!s.Required || cur == "") && !slices.ContainsFunc(s.Options, func(o plugin.SettingOption) bool { return o.Value == "" }) {
		labels = append(labels, none)
	}
	for _, o := range s.Options {
		labels = append(labels, o.Label)
		if o.Value == cur {
			chosen = o.Label
		}
	}
	sel := ui.Select(c.Key("select"), &chosen, labels).Label(s.Label).MaxWidth(320)
	if sel.Changed() {
		v := ""
		for _, o := range s.Options {
			if o.Label == chosen {
				v = o.Value
			}
		}
		app.saveSetting(id, s, v)
	}
	return sel
}

// saveSetting keeps v for the setting s of the plugin id. A value not
// fit is not kept, and its field keeps it to fix; one that fails to save
// goes back to the value kept. Either says why below the field.
func (app *App) saveSetting(id string, s plugin.Setting, v string) {
	st := &app.src
	if st.errs == nil {
		st.errs = map[string]string{}
	}
	k := settingKey(id, s.Key)
	setDraft := func(v string) {
		if d := st.drafts[k]; d != nil {
			*d = v
		}
	}
	kept, err := s.CheckValue(v)
	if err != nil {
		st.errs[k] = err.Error()
		return
	}
	delete(st.errs, k)
	if kept == app.Setting(id, s.Key) {
		setDraft(kept)
		return
	}
	if kept, err = app.SetSetting(id, s.Key, v); err != nil {
		setDraft(app.Setting(id, s.Key))
		st.errs[k] = "没保存上：" + err.Error()
		return
	}
	setDraft(kept)
}
