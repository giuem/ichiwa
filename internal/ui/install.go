package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/netguard"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// The parts of installing plugins: the plugins of the index, the field
// of owner/repo, the dialog that asks before installing or updating, and
// the one that asks before uninstalling.

// addSection is where sources are added: from the index, or from a
// repository.
func (app *App) addSection(c *ui.Context) {
	p := app.pal
	st := &app.Plugins
	ui.Column(c).Gap(12).MaxWidth(720).Children(func() {
		app.sectionTitle(c, "添加片源")
		ui.Text(c, "片源插件是别人写的，放在 GitHub 上。装之前会列出它要访问的网站，你同意了才装。").FontSize(13).LineHeight(1.5).TextColor(p.muted)
		// The field first: a link fills it, and what goes wrong shows
		// beside it, not below a long list.
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, "从仓库安装").FontSize(13).FontWeight(600).TextColor(p.text)
			ui.Text(c, "不在列表里的插件，填入它的 GitHub 仓库。").FontSize(12.5).TextColor(p.muted)
			busy := st.Preparing != "" && st.Preparing == normalizedRepo(st.Repo)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("repo"), &st.Repo).Label("GitHub 仓库").Placeholder("owner/repo").Grow(1).MaxWidth(360).
					OnSubmit(func() { app.PrepareInstall(st.Repo) })
				app.secondary(c.Key("repo-install"), nil, ternary(busy, "正在检查…", "安装")).Label("从仓库安装").
					Disabled(st.Busy()).OnClick(func() { app.PrepareInstall(st.Repo) })
			})
			if st.Preparing != "" && !busy {
				ui.Text(c, "正在检查 "+st.Preparing+"…").FontSize(12.5).TextColor(p.muted).Role(ui.RoleStatus)
			}
			if st.PrepareErr != "" {
				ui.Text(c, st.PrepareErr).FontSize(12.5).TextColor(p.accent).Role(ui.RoleAlert)
			}
		})
		// From this computer: for now here, and in the + menu once the
		// sources page has one.
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, "从本机安装").FontSize(13).FontWeight(600).TextColor(p.text)
			ui.Text(c, "装自己写的或别人发给你的插件：复制一份进一集，不经过插件列表核对。").FontSize(12.5).TextColor(p.muted)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				app.secondary(c.Key("local-folder"), nil, "从文件夹安装…").Disabled(st.Busy()).OnClick(app.pickLocalFolder)
				app.secondary(c.Key("local-zip"), nil, "从 zip 安装…").Disabled(st.Busy()).OnClick(app.pickLocalZip)
			})
			if st.LocalBusy != "" {
				ui.Text(c, "正在检查 "+st.LocalBusy+"…").FontSize(12.5).TextColor(p.muted).Role(ui.RoleStatus)
			}
			if st.LocalErr != "" {
				ui.Text(c, st.LocalErr).FontSize(12.5).TextColor(p.accent).Role(ui.RoleAlert)
			}
		})
		ui.Text(c, "插件列表").FontSize(13).FontWeight(600).TextColor(p.text).Margin(6, 0, 0)
		app.indexList(c, 0)
	})
}

// normalizedRepo is a repository as typed, as PrepareInstall takes it.
func normalizedRepo(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimSuffix(strings.TrimPrefix(s, "https://github.com/"), "/")
}

// indexList lists the plugins of the index, at most limit of them (0 for
// all), and says when there is no index or it is not the latest.
func (app *App) indexList(c *ui.Context, limit int) {
	p := app.pal
	st := &app.Plugins
	entries := app.SortedIndex()
	switch {
	case st.Index == nil && st.IndexBusy:
		ui.Text(c, "正在读取插件列表…").FontSize(12.5).TextColor(p.muted)
		return
	case st.Index == nil:
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, ternary(st.IndexErr == plugin.ErrIndexVersion.Error(), "需要更新一集才能读插件列表", "暂时读不到插件列表，检查网络后重试")).FontSize(12.5).TextColor(p.muted).Grow(1).Shrink(1)
			app.secondary(c.Key("index-retry"), iconRefresh, "重试").OnClick(func() { app.RefreshIndex(true) })
		})
		return
	case len(entries) == 0:
		ui.Text(c, "插件列表里还没有插件").FontSize(12.5).TextColor(p.muted)
	}
	if st.IndexStale && st.IndexErr != "" {
		ui.Text(c, "插件列表不是最新的").FontSize(12).TextColor(p.faint)
	}
	if limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	ui.Column(c).Gap(8).Role(ui.RoleList).Label("插件列表").Children(func() {
		for i := range entries {
			app.indexRow(c, &entries[i])
		}
	})
}

// indexRow is a plugin of the index: what it is, and the way to install
// it.
func (app *App) indexRow(c *ui.Context, e *plugin.IndexEntry) {
	p := app.pal
	st := &app.Plugins
	rec, installed := app.Installed(e.ID)
	installed = installed && plugin.SameRepo(rec.Repo, e.Repo)
	ui.Row(c.Key("idx-"+e.ID)).Gap(14).Padding(12, 16).Radius(14).Background(p.surface).AlignItems(ui.Center).Role(ui.RoleListItem).Children(func() {
		info := source.Info{ID: e.ID, Name: e.Name}
		if u := app.IconURL(e); u != "" {
			if bmp := app.posters.Get("", u); bmp != nil {
				ui.Box(c).Size(36, 36).Shrink(0).Radius(10).Clip().AccessHidden(true).Children(func() {
					ui.Image(c, bmp).Fill().Fit(ui.Cover)
				})
			} else {
				app.sourceIcon(c, info, 36)
			}
		} else {
			app.sourceIcon(c, info, 36)
		}
		ui.Column(c).Grow(1).Shrink(1).Gap(3).Children(func() {
			ui.Text(c, e.Name).FontSize(14).FontWeight(600).TextColor(p.text).SingleLine()
			if e.Description != "" {
				ui.Text(c, e.Description).FontSize(12).TextColor(p.muted).MaxLines(2)
			}
			ui.Text(c, e.Repo+" · 版本 "+e.Version).FontSize(11.5).TextColor(p.faint).SingleLine()
		})
		switch {
		case installed:
			ui.Text(c, "已安装").FontSize(12).TextColor(p.muted)
		case !e.Installable():
			ui.Text(c, "需要更新一集").FontSize(12).TextColor(p.muted)
		case st.Preparing == e.Repo:
			ui.Text(c, "正在下载…").FontSize(12).TextColor(p.muted)
		default:
			pillButton(c.Key("install"), nil, "安装", p.accent.Alpha(0.12), p.accent).Label("安装" + e.Name).Disabled(st.Busy()).
				OnClick(func() { app.PrepareInstall(e.Repo) })
		}
	})
}

// offerDialog asks the user before a plugin installs or updates. What
// the app says comes first, out of the scrolled part: the warnings, how
// many hosts it reaches and what it may do. Then the hosts, those an
// update adds first, and only then what the plugin says of itself, each
// on a line or two, so that none of it can pass for the app's.
func (app *App) offerDialog(c *ui.Context) {
	st := &app.Plugins
	o := st.Offer
	if o == nil {
		return
	}
	if !st.OfferOpen { // closed with Esc or a click beside it
		if st.Installing {
			st.OfferOpen = true
		} else {
			app.CancelOffer()
			return
		}
	}
	p := app.pal
	m := o.Manifest()
	update := o.Installed != "" && !o.Reinstall
	verb := "安装"
	switch {
	case o.Reinstall:
		verb = "重新安装"
	case update && plugin.CompareVersions(m.Version, o.Installed) > 0:
		verb = "更新"
	}
	title := verb + "“" + m.Name + "”？"
	hosts := orderHosts(m.Permissions(), o.Added)
	// In a small window the hosts scroll and shrink, so that the buttons
	// stay in view.
	w, h := c.Size()
	ui.DialogBase(c, &st.OfferOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.4))
		panel.Width(min(460, w-24)).MaxHeight(h-24).Radius(16).Background(p.bg).Shadow(0, 16, 48, 0, ui.RGBA(0, 0, 0, 0.3)).Label(title)
		if p.dark {
			panel.Border(1, p.hairline)
		}
		ui.Row(c).Padding(22, 24, 12).Gap(14).AlignItems(ui.Center).Shrink(0).Children(func() {
			app.sourceIcon(c, source.Info{ID: m.ID, Name: m.Name, Icon: o.Package.Icon}, 44)
			ui.Column(c).Gap(3).Grow(1).Shrink(1).Children(func() {
				ui.Text(c, title).FontSize(17).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(2).SingleLine()
				if o.Local != "" {
					// A path is the user's, but its names may be
					// anyone's: cleaned. The folder it is in shows on a
					// line, shortened in the middle; the file's name,
					// which says what installs, shows whole on its own,
					// as many lines as it takes.
					dir, file := localPath(o.Local)
					ui.Text(c, "来自 "+dir).FontSize(12.5).TextColor(p.muted).SingleLine()
					ui.Text(c, file).FontSize(12.5).TextColor(p.text)
				} else {
					ui.Text(c, "来自 github.com/"+o.Repo).FontSize(12.5).TextColor(p.muted).SingleLine()
				}
			})
		})
		ui.Column(c).Padding(0, 24, 12).Gap(8).Shrink(0).Children(func() {
			switch {
			case o.Local != "":
				app.note(c, "从本机安装，没有经过插件列表核对。")
			case !o.Listed:
				app.note(c, "这个插件不在插件列表里，没人核对过它。")
			}
			if o.Commit != "" {
				app.note(c, "这个仓库没有发布版本，装的是最新的源码。")
			}
			if o.Stale {
				app.note(c, "插件列表不是最新的，可能没有列出最近被移除的插件。")
			}
			// Websites are the hosts it names: neither the server of a
			// setting nor a host its headers send credentials to, which
			// the list below tells.
			sites, added := len(m.Hosts()), addedSites(o.Added)
			summary := fmt.Sprintf("它要访问 %d 个网站", sites)
			// "The new version" only of an update to a newer one: a
			// reinstall or an older version from this computer is
			// compared with the version installed.
			newer := verb == "更新"
			than := ternary(newer, "之前", "装着的版本")
			switch {
			case len(m.Network) == 0:
				summary = "它不访问网络"
			case m.AnyHost() && len(o.Added) > 0:
				summary = ternary(newer, "新版本", "它") + "可以访问任何网站，权限比" + than + "多"
			case m.AnyHost():
				summary = "它可以访问任何网站"
			case added > 0 && newer:
				summary = fmt.Sprintf("新版本要访问 %d 个网站，其中 %d 个是新增的", sites, added)
			case added > 0:
				summary = fmt.Sprintf("它要访问 %d 个网站，其中 %d 个是装着的版本不访问的", sites, added)
			case len(o.Added) > 0:
				summary = ternary(newer, "新版本", "它") + "要的权限比" + than + "多"
			case sites == 0:
				summary = "它只访问你在设置里填的服务器"
			}
			ui.Text(c, summary).FontSize(13).FontWeight(600).TextColor(p.text)
			risk := plugin.RiskNote
			if m.AnyHost() {
				risk += plugin.AnyHostNote
			}
			if len(m.UserServers()) > 0 {
				risk += plugin.UserServerNote
			}
			ui.Text(c, risk).FontSize(12).LineHeight(1.5).TextColor(p.muted)
		})
		ui.Box(c).Height(1).Shrink(0).Background(p.hairline)
		ui.Scroll(c.Key("offer")).MaxHeight(260).Shrink(1).Children(func() {
			ui.Column(c).Padding(12, 24, 14).Gap(10).Children(func() {
				if len(hosts) > 0 {
					ui.Column(c).Gap(4).Role(ui.RoleList).Label("要访问的网站").Children(func() {
						for _, h := range hosts {
							ui.Row(c.Key("host-" + h)).Gap(8).AlignItems(ui.Center).Role(ui.RoleListItem).Children(func() {
								ui.Text(c, plugin.PermissionLabel(h, m)).FontSize(12.5).TextColor(p.text).SingleLine().Selectable()
								if slices.Contains(o.Added, h) {
									ui.Text(c, "新增").FontSize(10.5).FontWeight(600).TextColor(p.accent).Padding(1, 6).Radius(999).Background(p.accent.Alpha(0.12))
								}
							})
						}
					})
				}
				fact := func(label, value string) {
					ui.Row(c.Key(label)).Gap(12).Children(func() {
						ui.Text(c, label).FontSize(12.5).TextColor(p.muted).Width(56).Shrink(0)
						ui.Text(c, value).FontSize(12.5).TextColor(p.text).Grow(1).Shrink(1).MaxLines(2)
					})
				}
				fact("版本", ternary(update, o.Installed+" → "+m.Version, m.Version))
				fact("许可", ternary(m.License != "", m.License, "未注明"))
				if m.Description != "" {
					fact("介绍", m.Description)
				}
			})
		})
		ui.Box(c).Height(1).Shrink(0).Background(p.hairline)
		ui.Row(c).Padding(14, 24, 18).Gap(10).Justify(ui.End).Shrink(0).Children(func() {
			app.secondary(c, nil, "取消").Disabled(st.Installing).OnClick(app.CancelOffer)
			app.primary(c, nil, ternary(st.Installing, "正在"+verb+"…", verb)).Disabled(st.Installing).OnClick(app.ConfirmOffer)
		})
	})
}

// localPath is the folder of a path from this computer, cleaned and at
// most 60 characters, and its file's name, cleaned.
func localPath(p string) (dir, file string) {
	dir = shortPath(plugin.CleanText(filepath.Dir(p), 1024), 60)
	file = plugin.CleanText(filepath.Base(p), 256)
	return dir, file
}

// shortPath is p at most max characters, what is cut out of its middle.
func shortPath(p string, max int) string {
	r := []rune(p)
	if len(r) <= max {
		return p
	}
	head := max / 3
	return string(r[:head]) + "…" + string(r[len(r)-(max-head-1):])
}

// orderHosts puts the hosts an update adds first.
func orderHosts(all, added []string) []string {
	out := slices.Clone(added)
	for _, h := range all {
		if !slices.Contains(added, h) {
			out = append(out, h)
		}
	}
	return out
}

// note is a line that asks for attention in a dialog.
func (app *App) note(c *ui.Context, text string) ui.Element {
	p := app.pal
	return ui.Text(c, text).FontSize(12.5).TextColor(p.text).Padding(8, 10).Radius(8).Background(p.accent.Alpha(0.1))
}

// uninstallDialog asks before a plugin is uninstalled.
func (app *App) uninstallDialog(c *ui.Context) {
	id := app.uninstallAsk
	if id == "" {
		return
	}
	if !app.uninstallOpen {
		app.uninstallAsk = ""
		return
	}
	p := app.pal
	name := app.SourceName(id)
	ui.DialogBase(c, &app.uninstallOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.4))
		panel.Width(400).Radius(16).Background(p.bg).Padding(24).Gap(12).Shadow(0, 16, 48, 0, ui.RGBA(0, 0, 0, 0.3)).
			Label("卸载" + name)
		if p.dark {
			panel.Border(1, p.hairline)
		}
		ui.Text(c, "卸载“"+name+"”？").FontSize(17).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(2)
		ui.Text(c, "观看记录和追剧都会保留，重新安装后接着看。这个片源保存的设置会删除。").FontSize(13.5).LineHeight(1.5).TextColor(p.muted)
		ui.Row(c).Gap(10).Justify(ui.End).Margin(8, 0, 0).Children(func() {
			app.secondary(c, nil, "取消").OnClick(func() { app.uninstallAsk, app.uninstallOpen = "", false })
			app.primary(c, nil, "卸载").OnClick(func() {
				app.uninstallAsk, app.uninstallOpen = "", false
				app.Uninstall(id)
			})
		})
	})
}

// askUninstall asks before uninstalling the plugin id.
func (app *App) askUninstall(id string) { app.uninstallAsk, app.uninstallOpen = id, true }

// blockedBanner tells the source shown was taken off the index.
func (app *App) blockedBanner(c *ui.Context) {
	if app.Src == nil || !app.Plugins.Blocked[app.Src.Info().ID] || !app.IsInstalled(app.Src) {
		return
	}
	p := app.pal
	ui.Row(c.Key("blocked")).Gap(12).Padding(10, pagePad).AlignItems(ui.Center).Background(p.accent.Alpha(0.1)).Role(ui.RoleAlert).Children(func() {
		ui.Text(c, app.Src.Info().Name+"已被移出插件列表，建议卸载").FontSize(12.5).TextColor(p.text).Grow(1).Shrink(1)
		app.secondary(c, nil, "管理片源").OnClick(func() { app.Go(core.PageSources) })
	})
}

// addedSites counts the websites among the permissions an update adds:
// not the hosts that get credentials, nor the server of a setting.
func addedSites(added []string) int {
	n := 0
	for _, h := range added {
		if _, setting := netguard.SettingKey(h); !setting && h != netguard.AnyHost && !strings.HasPrefix(h, plugin.CredentialPrefix) {
			n++
		}
	}
	return n

}

// pickLocalFolder asks for a plugin folder to install from.
func (app *App) pickLocalFolder() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      app.win,
		Title:       "选择插件文件夹",
		Message:     "从文件夹安装插件：复制一份进一集，之后文件夹改了也不影响",
		ButtonLabel: "安装",
		Directory:   true,
	})
	if err == nil && len(paths) > 0 {
		app.PrepareLocal(paths[0])
	}
}

// pickLocalZip asks for a plugin.zip to install from.
func (app *App) pickLocalZip() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      app.win,
		Title:       "选择插件包",
		Message:     "从 zip 安装插件",
		ButtonLabel: "安装",
		Filters:     []mygo.FileFilter{{Name: "插件包", Extensions: []string{"zip"}}},
	})
	if err == nil && len(paths) > 0 {
		app.PrepareLocal(paths[0])
	}
}
