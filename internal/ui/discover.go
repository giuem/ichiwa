package ui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// The Discover tab of the sources page (§14), the dialog that installs
// from a repository and that of the developer mode.

// discoverMinW is how narrow a card of Discover may be.
const discoverMinW = 260

// discoverTab is the plugins of the index, as cards to install, which a
// search filters as it is typed.
func (app *App) discoverTab(c *ui.Context) {
	p := app.pal
	st := &app.Plugins
	ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Margin(0, 0, 18).Children(func() {
		ui.Text(c, "片源插件是别人写的，只装你信任的。").FontSize(13).TextColor(p.muted).LineHeight(1.45).
			Grow(1).Shrink(1).MinWidth(180)
		ui.SearchField(c.Key("find"), &app.src.query).Label("搜索插件").Placeholder("搜索插件").Width(240).Shrink(1).MinWidth(160)
	})
	retry := func() {
		app.secondary(c.Key("index-retry"), iconRefresh, ternary(st.IndexBusy, "正在读取…", "重试")).
			Disabled(st.IndexBusy).OnClick(func() { app.RefreshIndex(true) })
	}
	switch {
	case st.Index == nil && st.IndexBusy:
		s := app.shimmer(c)
		ui.Grid(c).Columns(app.discoverColumns(c)).GapX(16).GapY(16).Label("正在读取插件列表").Children(func() {
			for i := range 6 {
				s.bone(c.Key(i), 14).Height(150)
			}
		})
		return
	case st.Index == nil:
		ui.Column(c).Padding(40, 0).Gap(12).AlignItems(ui.Center).Role(ui.RoleAlert).Children(func() {
			ui.Text(c, ternary(st.IndexErr == plugin.ErrIndexVersion.Error(), "需要更新一集才能读插件列表", "暂时读不到插件列表，检查网络后重试")).
				FontSize(13).TextColor(p.muted).TextAlign(ui.Center)
			retry()
		})
		return
	}
	if st.IndexStale && st.IndexErr != "" {
		ui.Row(c.Key("stale")).Gap(10).Padding(8, 8, 8, 12).Radius(10).Background(p.surface).AlignItems(ui.Center).Margin(0, 0, 16).Children(func() {
			ui.Text(c, "插件列表不是最新的，可能少了最近的插件和更新").FontSize(12.5).TextColor(p.muted).Grow(1).Shrink(1).MinWidth(0)
			retry()
		})
	}
	entries := filterIndex(app.SortedIndex(), app.src.query)
	switch {
	case len(st.Index.Plugins) == 0:
		ui.Text(c, "插件列表里还没有插件").FontSize(13).TextColor(p.muted).Padding(40, 0).AlignSelf(ui.Center)
		return
	case len(entries) == 0:
		ui.Text(c, "没有找到“"+strings.TrimSpace(app.src.query)+"”").FontSize(13).TextColor(p.muted).Padding(40, 0).AlignSelf(ui.Center).
			Role(ui.RoleStatus)
		return
	}
	ui.Grid(c.Key("index")).Columns(app.discoverColumns(c)).GapX(16).GapY(16).Role(ui.RoleList).Label("插件列表").Children(func() {
		for i := range entries {
			app.indexCard(c.Key(entries[i].ID), &entries[i])
		}
	})
}

// discoverColumns is how many cards of Discover fit side by side.
func (app *App) discoverColumns(c *ui.Context) int {
	return max(1, int((app.contentWidth(c)+16)/(discoverMinW+16)))
}

// filterIndex is the entries whose name, description or repository has
// query, ignoring case; all of them for none.
func filterIndex(entries []plugin.IndexEntry, query string) []plugin.IndexEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return entries
	}
	var out []plugin.IndexEntry
	for _, e := range entries {
		for _, s := range []string{e.Name, e.Description, e.Repo} {
			if strings.Contains(strings.ToLower(s), q) {
				out = append(out, e)
				break
			}
		}
	}
	return out
}

// indexCard is a plugin of the index: who made it and what it does, a
// link to its repository, and the way to install it, or that it is.
func (app *App) indexCard(c *ui.Context, e *plugin.IndexEntry) {
	p := app.pal
	st := &app.Plugins
	rec, installed := app.Installed(e.ID)
	installed = installed && plugin.SameRepo(rec.Repo, e.Repo)
	owner, _, _ := strings.Cut(e.Repo, "/")
	ui.Column(c).Padding(16).Gap(10).Radius(14).Background(p.surface).Border(0.5, p.hairline).Role(ui.RoleListItem).Label(e.Name).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			info := source.Info{ID: e.ID, Name: e.Name}
			u := app.IconURL(e)
			if u == "" {
				u = ownerAvatar(e.Repo)
			}
			app.pictureTile(c, info, u, 36)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				l := ui.Link(c, e.Name, repoURL(e.Repo)).FontSize(14).FontWeight(600).TextColor(p.text).SingleLine()
				tooltip(c, l, "在浏览器里打开仓库")
				ui.Text(c, owner).FontSize(12).TextColor(p.muted).SingleLine()
			})
		})
		desc := e.Description
		if desc == "" {
			desc = e.Repo
		}
		fullTip(c, ui.Text(c, desc).FontSize(12.5).TextColor(p.muted).LineHeight(1.4).Lines(2, 2).Grow(1), desc)
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(30).Children(func() {
			ui.Text(c, "版本 "+e.Version).FontSize(12).TextColor(p.faint).Grow(1).Shrink(1).MinWidth(0).SingleLine()
			status := func(icon *ui.SVG, text string) {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					if icon != nil {
						ui.Icon(c, icon).Size(13, 13).TextColor(p.muted)
					}
					ui.Text(c, text).FontSize(12.5).TextColor(p.muted)
				})
			}
			switch {
			case installed:
				status(iconCheck, "已安装")
			case !e.Installable():
				status(nil, "需要更新一集")
			case st.Preparing == e.Repo:
				status(nil, "正在下载…")
			default:
				pillButton(c.Key("install"), nil, "安装", p.accent.Alpha(0.12), p.accent).Height(30).Label("安装" + e.Name).
					Disabled(st.Busy()).OnClick(func() { app.PrepareInstall(e.Repo) })
			}
		})
	})
}

// dialogPanel gives a dialog's panel the app's look, w wide at most.
func (app *App) dialogPanel(c *ui.Context, backdrop, panel ui.Element, w float32, label string) {
	p := app.pal
	ww, _ := c.Size()
	backdrop.Background(ui.RGBA(0, 0, 0, 0.4))
	panel.Width(min(w, ww-24)).Radius(16).Background(p.bg).Padding(24).Gap(10).Shadow(0, 16, 48, 0, ui.RGBA(0, 0, 0, 0.3)).Label(label)
	if p.dark {
		panel.Border(1, p.hairline)
	}
}

// repoDialog installs from a repository on GitHub: a field, which Enter
// or Install checks, and what went wrong below it. A link of the website
// opens it, being checked.
func (app *App) repoDialog(c *ui.Context) {
	st := &app.Plugins
	if !st.RepoOpen {
		if app.src.repoShown {
			// Closed with Esc or a click beside it: the check goes too.
			app.src.repoShown = false
			app.CloseRepoDialog()
		}
		return
	}
	app.src.repoShown = true
	p := app.pal
	busy := st.Preparing != ""
	empty := strings.TrimSpace(st.Repo) == ""
	install := func() {
		if !st.Busy() && !empty {
			app.PrepareInstall(st.Repo)
		}
	}
	ui.DialogBase(c.Key("repo-dialog"), &st.RepoOpen, func(backdrop, panel ui.Element) {
		app.dialogPanel(c, backdrop, panel, 420, "从 GitHub 安装")
		ui.Text(c, "从 GitHub 安装").FontSize(17).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(2)
		ui.Text(c, "填入插件的仓库，owner/repo 或仓库的地址。装之前会列出它要访问的网站，你同意了才装。").FontSize(13).LineHeight(1.5).TextColor(p.muted)
		in := ui.TextInput(c.Key("repo"), &st.Repo).Label("GitHub 仓库").Placeholder("owner/repo").AutoFocus().
			Invalid(st.PrepareErr != "").Margin(4, 0, 0)
		if in.Submitted() {
			install()
		}
		switch {
		case busy:
			ui.Text(c, "正在检查 "+st.Preparing+"…").FontSize(12.5).TextColor(p.muted).Role(ui.RoleStatus)
		case st.PrepareErr != "":
			in.ErrorMessage(ui.Text(c, st.PrepareErr).FontSize(12.5).TextColor(p.accent).Role(ui.RoleAlert))
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(8, 0, 0).Children(func() {
			app.secondary(c, nil, "取消").OnClick(app.CloseRepoDialog)
			app.primary(c, nil, ternary(busy, "正在检查…", "安装")).Label("安装").Disabled(st.Busy() || empty).OnClick(install)
		})
	})
}

// devDialog is the developer mode: a plugin loaded from a folder,
// reloaded as its files change.
func (app *App) devDialog(c *ui.Context) {
	if !app.src.devOpen {
		return
	}
	p := app.pal
	ui.DialogBase(c.Key("dev-dialog"), &app.src.devOpen, func(backdrop, panel ui.Element) {
		app.dialogPanel(c, backdrop, panel, 460, "开发者模式")
		ui.Text(c, "开发者模式").FontSize(17).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(2)
		ui.Text(c, "从本机的文件夹加载正在开发的片源插件，文件改动后自动重新加载。开着时，它在“已安装”的最上面。").FontSize(13).LineHeight(1.5).TextColor(p.muted)
		if app.Dev.Dir != "" {
			ui.Column(c).Gap(4).Padding(12, 14).Radius(12).Background(p.surface).Margin(4, 0, 0).Children(func() {
				ui.Text(c, "文件夹").FontSize(11.5).FontWeight(600).TextColor(p.muted)
				ui.Text(c, plugin.CleanText(app.Dev.Dir, 1024)).FontSize(12.5).TextColor(p.text).Selectable()
				switch {
				case app.Dev.Err != "":
					ui.Text(c, "加载失败："+plugin.CleanText(app.Dev.Err, 600)).FontSize(12).TextColor(p.accent).Role(ui.RoleAlert).Margin(4, 0, 0).MaxLines(6)
				case app.Dev.Plugin != nil:
					ui.Text(c, "已加载 "+app.Dev.Plugin.Info().Name+" "+app.Dev.Plugin.Info().Version).FontSize(12).TextColor(p.muted).Margin(4, 0, 0)
				}
			})
		}
		ui.Row(c).Gap(10).Wrap().Margin(8, 0, 0).Children(func() {
			app.secondary(c, nil, ternary(app.Dev.Dir == "", "选择文件夹…", "换一个文件夹…")).OnClick(app.pickDevFolder)
			if app.Dev.Dir != "" {
				app.secondary(c, iconRefresh, "重新加载").OnClick(app.ReloadDev)
				app.secondary(c, iconX, "关闭开发者模式").OnClick(app.closeDev)
			}
		})
		ui.Row(c).Justify(ui.End).Margin(8, 0, 0).Children(func() {
			app.primary(c, nil, "完成").OnClick(func() { app.src.devOpen = false })
		})
	})
}
