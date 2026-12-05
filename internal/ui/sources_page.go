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
	// settingsOf is the plugin whose settings the sheet shows, while
	// settingsOpen; settingsFocus the key of the setting that takes the
	// focus as it opens.
	settingsOf    *plugin.Plugin
	settingsOpen  bool
	settingsFocus string
	// logOf is the plugin whose log the page showed last, logScroll how
	// far it is scrolled, logProblems that only warnings and errors show.
	logOf       string
	logScroll   ui.ScrollState
	logProblems bool
	// hosts are the plugins whose hosts are all listed.
	hosts map[string]bool
	// devOpen shows the dialog of the developer mode.
	devOpen bool
	// repoShown tells the dialog of a repository showed in the last
	// frame, to tell it closed.
	repoShown bool
	// scrolls are how far each tab is scrolled.
	scrolls [2]ui.ScrollState
}

// tileSize is the size of the icon at the top of a plugin's card.
const tileSize = 44

// statusMaxW is how wide the line of how an install goes gets.
const statusMaxW = 820

// sourcesPage manages the sources: the plugins installed, and those of
// the index to install.
func (app *App) sourcesPage(c *ui.Context) {
	if app.LogOf != "" {
		app.logPage(c, app.LogOf)
		return
	}
	st := &app.Plugins
	parts := func() ui.Element {
		tab := st.Tab
		seg := ui.Segmented(c.Key("tab"), &tab, "已安装", "发现").Label("显示")
		if seg.Changed() {
			app.SetTab(tab)
		}
		return seg
	}
	sc := &app.src.scrolls[st.Tab]
	body := func() {
		if st.Tab == core.TabDiscover {
			app.discoverTab(c)
		} else {
			app.installedTab(c)
		}
	}
	if app.form.touch() {
		app.settingsDialog(c)
		// As iOS's pages: the parts under the large title, which scroll
		// with the rest, and the version at the foot.
		app.scrollPage(c, "sources-"+itoa(st.Tab), sc, "片源", nil, func() { app.addMenu(c) }, nil, func() {
			app.largeTitle(c, "", "片源", "")
			parts().AlignSelf(ui.Stretch).Height(36).Margin(-6, 0, 16)
			app.sourcesStatus(c)
			body()
			if v := mygo.App.Version(); v != "" {
				ui.Text(c, "一集 v"+v).FontSize(12).TextColor(app.pal.faint).AlignSelf(ui.Center).Margin(28, 0, 0)
			}
		})
		return
	}
	app.header(c, "片源", "", func() {
		parts()
		app.addMenu(c)
	})
	app.sourcesStatus(c)
	app.settingsDialog(c)
	app.scrollTop = sc
	ui.Scroll(c.Key("sources-"+itoa(st.Tab))).TrackScroll(sc).Grow(1).Padding(4, app.m().pagePad, 28).Children(body)
}

// addMenu is the + by the title: the ways to add a source, and the
// developer mode.
func (app *App) addMenu(c *ui.Context) {
	st := &app.Plugins
	b := app.barButton(c.Key("add"), iconPlus, 18, "添加片源")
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
	// On a touch screen it is in the page, padded already.
	ui.Box(c).Padding(0, ternary(app.form.touch(), 0, app.m().pagePad), 10).Children(func() {
		row := ui.Row(c.Key("status")).Gap(8).Padding(8, 8, 8, 12).Radius(10).AlignItems(ui.Center).MaxWidth(statusMaxW).
			Background(ternary(alert, p.accent.Alpha(0.1), p.surface))
		row.Children(func() {
			t := ui.Text(c, text).FontSize(12.5).TextColor(p.text).Grow(1).Shrink(1).MinWidth(0)
			if !alert {
				t.Role(ui.RoleStatus)
				return
			}
			t.Role(ui.RoleAlert)
			app.hitSized(iconButton(c.Key("dismiss"), iconX, 12, p.muted, "知道了")).OnClick(func() { st.LocalErr, st.PrepareErr = "", "" })
		})
	})
}

// installedTab is a card of each plugin installed, in the switcher's
// order, the developer mode's first; then those that did not load.
func (app *App) installedTab(c *ui.Context) {
	p := app.pal
	st := &app.Plugins
	ui.Column(c.Key("installed")).Gap(16).Children(func() {
		if st.StoreErr != "" {
			app.note(c, st.StoreErr).Role(ui.RoleAlert)
		}
		recs := app.InstalledList()
		all := app.Sources.All()
		if len(recs) > 0 || len(all) > 0 {
			ui.Row(c).GapX(12).GapY(8).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, ternary(app.form == formTabs, "打开的片源可以在首页顶部随时切换。", "打开的片源会出现在侧栏顶部，可以随时切换。")).FontSize(13).TextColor(p.muted).Grow(1).Shrink(1).MinWidth(200)
				if len(recs) > 0 {
					app.button(c.Key("check"), pillSecondary, iconRefresh, ternary(st.Checking, "正在检查…", "检查更新")).
						Disabled(st.Checking).OnClick(func() { app.CheckUpdates(true) })
				}
			})
		}
		if len(all) == 0 && len(recs) == 0 && app.Dev.Dir == "" {
			ui.Column(c).Gap(12).Padding(48, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "还没有安装片源").FontSize(16).Bold().TextColor(p.text)
				ui.Text(c, "在“发现”里找一个装上，或者用右上角的 + 从 GitHub、本机安装。").FontSize(13).TextColor(p.muted).TextAlign(ui.Center)
				app.button(c.Key("discover"), pillPrimary, nil, "去发现").OnClick(func() { app.SetTab(core.TabDiscover) })
			})
			return
		}
		ui.Grid(c.Key("cards")).Columns(app.discoverColumns(c)).GapX(16).GapY(16).Children(func() {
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
		})
	})
}

// cardNote is a line a card says of its plugin; alert ones are in the
// accent, by a dot of it.
type cardNote struct {
	text  string
	alert bool
}

// pluginCard is a plugin's card, one of a grid: its icon, and corner, its
// switch, beside it; what is said of it; body; and at its foot, actions,
// its buttons. One turned off fades, but for its controls. The one marked
// is ringed in the accent, and scrolled to as it first shows, unless
// reveal leaves that to its settings.
func (app *App) pluginCard(c *ui.Context, marked bool, name string, on, reveal bool, tile, about, corner, actions, body func()) {
	p := app.pal
	st := &app.Plugins
	fade := ternary[float32](on, 1, 0.5)
	card := app.sheet(ui.Column(c).Padding(16).Gap(10).Radius(16)).Role(ui.RoleGroup).Label(name)
	ring := card.AnimateTo("marked", boolf(marked), ui.Animation{Duration: 240 * time.Millisecond})
	card.Border(ternary[float32](ring > 0, 1, 0.5), p.hairline.Mix(p.accent, ring)).
		Shadow(0, 0, 0, 3*ring, p.accent.Alpha(0.2*ring))
	if marked && reveal && st.Reveal {
		st.Reveal = false
		card.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &ui.Smooth})
	}
	card.Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Shrink(0).Opacity(fade).Children(tile)
			ui.Spacer(c)
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(corner)
		})
		ui.Column(c).Gap(3).MinWidth(0).Opacity(fade).Children(about)
		if body != nil {
			ui.Column(c).Gap(8).MinWidth(0).Children(body)
		}
		if actions != nil {
			// The foot keeps to the bottom of a card taller than its row's.
			ui.Spacer(c)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Margin(4, 0, 0).Children(actions)
		}
	})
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
			app.tag(c, badge).Shrink(0)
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
	// The settings asked for open, the first required setting not
	// filled in taking the focus, once.
	hasSettings := on && plug != nil && len(plug.Manifest().Settings) > 0
	if marked && st.FocusSetup {
		st.FocusSetup = false
		if hasSettings {
			app.openSettings(plug, true)
		}
	}
	var body func()
	if on && plug != nil {
		body = func() { app.permissionLine(c.Key("perms"), id, plug.Manifest()) }
	}
	update := installed && st.Updates[id] != nil && !st.Blocked[id]
	// Neither until the source said who is signed in.
	account := on && core.CanSignIn(s) && !app.NeedsSetup(s) && app.AccountKnown(s)
	var actions func()
	if update || account || hasSettings || dev {
		actions = func() {
			if dev {
				app.cardButton(c.Key("reload"), iconRefresh, "重新加载").Label("重新加载" + info.Name).OnClick(app.ReloadDev)
				if core.HasLog(s) {
					app.cardButton(c.Key("log"), nil, "日志").Label(info.Name + "的日志").OnClick(func() { app.LogOf = id })
				}
			}
			if hasSettings {
				label := "设置"
				var b ui.Element
				if app.NeedsSetup(s) {
					b = app.button(c.Key("settings"), pillPrimary, iconSliders, label)
				} else {
					b = app.cardButton(c.Key("settings"), iconSliders, label)
				}
				b.Label(info.Name + "的设置")
				b.OnClick(func() { app.openSettings(plug, false) })
			}
			if account {
				if acct != nil {
					app.cardButton(c.Key("signout"), nil, "退出登录").Label("退出" + info.Name + "的登录").OnClick(func() { app.SignOut(id) })
				} else {
					app.button(c.Key("signin"), pillPrimary, iconUser, "登录").Label("登录" + info.Name).OnClick(func() { app.SignIn(id) })
				}
			}
			if update {
				v := st.Updates[id].Manifest().Version
				app.button(c.Key("update"), pillTinted, nil, "更新到 "+v).
					Label("把" + info.Name + "更新到 " + v).Disabled(st.Busy()).OnClick(func() { app.ConfirmUpdate(id) })
			}
		}
	}
	app.pluginCard(c, marked, info.Name, on, true, func() {
		app.pluginTile(c, info, repo, tileSize)
	}, func() {
		app.cardAbout(c, info.Name, info.Version, badge, from, fromTail, repo, signedIn, notes)
	}, func() {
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
	}, actions, body)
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
	b := app.hitSized(iconButton(c.Key("more"), iconMore, 18, app.pal.muted, "更多")).Label(name + "的更多操作")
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
	// A phone's or a tablet's files are not the user's to browse.
	if path == "" || app.form.touch() {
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
	}, nil, func() {
		app.errorBlock(c, plugin.CleanText(app.Dev.Err, 600))
	})
}

// cardButton is a quiet button on a plugin's card, which stands out of
// the card's fill.
func (app *App) cardButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	p := app.pal
	return pillSized(c, app.m().button, icon, label, p.elevated, p.text).Border(1, p.hairline)
}

// errorBlock is why a plugin did not load, in a box of its own on its
// card, to read and copy.
func (app *App) errorBlock(c *ui.Context, text string) {
	p := app.pal
	ui.Text(c, text).Font("monospace").FontSize(11.5).TextColor(p.text).LineHeight(1.45).Selectable().
		Padding(8, 10).Radius(8).Background(p.bg.Alpha(0.7)).Border(0.5, p.hairline).MaxLines(8)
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
	}, nil, func() {
		if loaded {
			ui.Text(c, "开发者模式正在用同一个片源，这一个暂时不用。").FontSize(12.5).TextColor(p.muted)
			return
		}
		app.errorBlock(c, st.LoadErr[id])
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

// openSettings opens the sheet of the settings of plug; focus gives its
// first required setting not filled in the focus.
func (app *App) openSettings(plug *plugin.Plugin, focus bool) {
	st := &app.src
	st.settingsOf, st.settingsOpen, st.settingsFocus = plug, true, ""
	if focus {
		if missing := plug.MissingSettings(); len(missing) > 0 {
			st.settingsFocus = missing[0].Key
		}
	}
}

// settingsDialog is the sheet of the settings of a plugin, open while it
// is loaded and turned on.
func (app *App) settingsDialog(c *ui.Context) {
	st := &app.src
	plug := st.settingsOf
	if plug == nil {
		return
	}
	info := plug.Info()
	loaded := plug == app.Dev.Plugin || app.Sources.Get(info.ID) == plug
	if !st.settingsOpen || !loaded || !app.SourceOn(info.ID) {
		st.settingsOf, st.settingsOpen = nil, false
		return
	}
	p := app.pal
	focus := st.settingsFocus
	st.settingsFocus = ""
	app.dialog(c.Key("settings-dialog"), &st.settingsOpen, 460, info.Name+"的设置", func(backdrop, panel ui.Element) {
		panel.Gap(16)
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			rec, _ := app.Installed(info.ID)
			app.pluginTile(c, info, rec.Repo, 36)
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, info.Name).FontSize(17).Bold().TextColor(p.text).SingleLine().Role(ui.RoleHeading).Level(2)
				ui.Text(c, "设置").FontSize(12.5).TextColor(p.muted)
			})
		})
		ui.Box(c).Height(1).Margin(0, -24).Background(p.hairline)
		ui.Scroll(c.Key("fields")).MaxHeight(420).Shrink(1).Children(func() {
			ui.Column(c).Gap(18).Padding(2).Children(func() {
				for _, set := range plug.Manifest().Settings {
					app.settingField(c.Key("set-"+set.Key), info.ID, set, set.Key == focus)
				}
			})
		})
		app.dialogActions(c, func() {
			app.dialogButton(c.Key("done"), pillPrimary, nil, "完成").OnClick(func() { st.settingsOpen = false })
		}).Margin(4, 0, 0)
	})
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
		st.settingsOf, st.settingsOpen = nil, false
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
