package ui

import (
	"hash/fnv"

	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// sourceIcons are the sources' icons as drawn, by their bytes, so that a
// source that changes its icon, or another of the same ID, shows its own;
// nil for an icon that does not decode.
var sourceIcons = map[string]*ui.Bitmap{}

// sourceIcon draws the icon of a source, or the first letter of its name
// when it has none.
func (app *App) sourceIcon(c *ui.Context, info source.Info, size float32) {
	var bmp *ui.Bitmap
	if len(info.Icon) > 0 {
		var ok bool
		if bmp, ok = sourceIcons[string(info.Icon)]; !ok {
			bmp, _ = ui.DecodeBitmapScaled(info.Icon, 256)
			sourceIcons[string(info.Icon)] = bmp
		}
	}
	if bmp == nil {
		monogram(c, info.Name, info.ID, size)
		return
	}
	ui.Box(c).Size(size, size).Shrink(0).Radius(size * 0.28).Clip().AccessHidden(true).Children(func() {
		ui.Image(c, bmp).Fill().Fit(ui.Cover)
	})
}

// monogram is the icon of a source that has none: the first letter of
// its name, on colors its id chooses, which stay as it is renamed.
func monogram(c *ui.Context, name, id string, size float32) {
	h := fnv.New32a()
	h.Write([]byte(id))
	hue := float32(h.Sum32() % 360)
	top, bottom := ui.Oklch(0.72, 0.13, hue), ui.Oklch(0.56, 0.16, hue+24)
	ui.Box(c).Size(size, size).Shrink(0).Radius(size*0.28).Center().AccessHidden(true).Gradient(top, bottom, 180).Children(func() {
		ui.Text(c, firstRune(name)).FontSize(size * 0.5).Bold().TextColor(white)
	})
}

// sourceName is the name of a source as the switcher lists it.
func (app *App) sourceName(s source.Source) string {
	name := s.Info().Name
	if app.DevSource(s) {
		name += "（开发中）"
	}
	return name
}

// sourceMenu lists the sources turned on, and the way to manage them.
func (app *App) sourceMenu(m *ui.Menu) {
	for _, s := range app.SourcesOn() {
		info := s.Info()
		if m.Item(app.sourceName(s)).ID("src-" + info.ID).Radio(app.Src == s).Chosen() {
			app.SwitchSource(s)
		}
	}
	m.Separator()
	if m.Item("管理片源…").Chosen() {
		app.Go(core.PageSources)
	}
}

// sourceSwitch draws the switcher at the top of the sidebar: the source
// shown, which opens the list of the others; with none, the way to add one.
func (app *App) sourceSwitch(c *ui.Context) {
	p := app.pal
	if app.Src == nil {
		label := ternary(len(app.Sources.All()) > 0, "打开片源", "添加片源")
		b := ui.ButtonBase(c.Key("source")).Height(38).PaddingX(8).Gap(10).Radius(8).AlignItems(ui.Center).Justify(ui.Start).
			Label(label)
		if app.Page == core.PageSources {
			b.Current(ui.CurrentPage)
		}
		pressable(b, ui.Transparent, p.hover, 0.98)
		b.Children(func() {
			ui.Box(c).Size(24, 24).Radius(7).Center().Background(p.accent.Alpha(0.12)).Children(func() {
				ui.Text(c, "+").FontSize(16).Bold().TextColor(p.accent)
			})
			ui.Text(c, label).FontSize(13.5).FontWeight(600).TextColor(p.text).Grow(1).SingleLine()
		})
		if b.Clicked() {
			app.Go(core.PageSources)
		}
		return
	}
	info := app.Src.Info()
	name := app.sourceName(app.Src)
	b := ui.ButtonBase(c.Key("source")).Height(38).PaddingX(8).Gap(10).Radius(8).AlignItems(ui.Center).Justify(ui.Start).
		Label("片源：" + name).Description("切换片源")
	pressable(b, ui.Transparent, p.hover, 0.98)
	acct := app.Account(app.Src)
	if acct != nil {
		b.Height(44).Label("片源：" + name + "，已登录：" + acct.Name)
	}
	if app.NeedsSetup(app.Src) {
		b.Label("片源：" + name + "，" + plugin.SetupMessage)
	}
	b.Children(func() {
		app.sourceIcon(c, info, 24)
		ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				fullTip(c, ui.Text(c, name).FontSize(13.5).FontWeight(600).TextColor(p.text).Shrink(1).SingleLine(), name)
				// Its required settings are not filled in (§14).
				if app.NeedsSetup(app.Src) {
					ui.Box(c.Key("setup-dot")).Size(6, 6).Radius(3).Shrink(0).Background(p.accent)
				}
			})
			// The account signed in, under the name (§14).
			if acct != nil {
				ui.Text(c, acct.Name).FontSize(11).TextColor(p.muted).SingleLine()
			}
		})
		ui.Icon(c, iconChevronDown).Size(12, 12).TextColor(p.muted)
	})
	b.Menu(app.sourceMenu)
	if app.Dev.Err != "" {
		ui.Text(c, "开发插件加载失败："+app.Dev.Err).FontSize(11).TextColor(p.muted).Padding(2, 10).MaxLines(3)
	}
}

// guidePage shows, while no source is on, what sources are and where to
// add one, or, with some installed and all turned off, to turn one on.
// With records of the versions that had Hongguo built in, it leads to
// installing its plugin first.
func (app *App) guidePage(c *ui.Context) {
	p := app.pal
	st := &app.Plugins
	none := len(app.Sources.All()) == 0
	legacy := none && app.LegacyMissing()
	blocked := legacy && app.LegacyBlocked()
	legacy = legacy && !blocked
	title, text := "还没有片源", "片源提供可以看的剧。添加一个片源，就能在这里浏览、搜索和播放。"
	switch {
	case blocked:
		title, text = "红果短剧暂时不能安装", "红果短剧插件已被移出插件列表，暂时不能安装。之前的观看记录和追剧都还在，可以先装别的片源。"
	case legacy:
		title, text = "装上红果短剧，接着看", "一集不再自带片源，红果短剧现在是一个片源插件。装上它，之前的观看记录、追剧和播放进度都还在。"
	case !none:
		title, text = "没有打开的片源", "装好的片源都关掉了。在片源页打开一个，就能在这里浏览、搜索和播放。"
	}
	app.tell(c, title)
	ui.Box(c).Height(max(c.TitleBar().Height, 28) + 10).DragWindow()
	ui.Column(c).Grow(1).Center().Gap(10).Padding(40).Children(func() {
		ui.Box(c).Size(64, 64).Radius(999).Background(p.surface).Center().Margin(0, 0, 6).Children(func() {
			ui.Icon(c, iconFilm).Size(26, 26).TextColor(p.muted)
		})
		ui.Text(c, title).FontSize(16).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(1)
		ui.Text(c, text).FontSize(13).TextColor(p.muted).TextAlign(ui.Center).MaxWidth(420)
		ui.Row(c).Gap(10).Margin(10, 0, 0).Children(func() {
			if legacy {
				busy := st.Preparing != "" || st.Installing
				app.primary(c.Key("legacy"), nil, ternary(busy, "正在检查…", "安装红果短剧")).Disabled(st.Busy()).OnClick(app.InstallLegacy)
				app.secondary(c, nil, "管理片源").OnClick(func() { app.Go(core.PageSources) })
			} else {
				app.primary(c, nil, "管理片源").OnClick(func() { app.Go(core.PageSources) })
			}
		})
		// Without the index, the list below tells so, and how to try again.
		if legacy && st.PrepareErr != "" && st.Index != nil {
			ui.Text(c, st.PrepareErr).FontSize(12.5).TextColor(p.accent).Role(ui.RoleAlert).TextAlign(ui.Center).MaxWidth(420)
		}
		if none {
			ui.Column(c).Gap(10).Margin(24, 0, 0).Width(520).MaxWidth(520).Children(func() {
				ui.Text(c, "从插件列表安装").FontSize(13).FontWeight(600).TextColor(p.text)
				app.indexList(c, 5)
				if !legacy && st.PrepareErr != "" {
					ui.Text(c, st.PrepareErr).FontSize(12.5).TextColor(p.accent).Role(ui.RoleAlert)
				}
			})
		}
	})
}

// logPageLines is how much of a log the page shows: the newest lines.
const logPageLines = 500

// logPage shows the log of the source id as it grows.
func (app *App) logPage(c *ui.Context, id string) {
	p := app.pal
	lines, ok := app.LogLines(id, logPageLines)
	if !ok {
		app.LogOf = ""
		return
	}
	_ = app.Dev.LogGen // it changes as lines come, redrawing them
	name := app.SourceName(id)
	closeLog := func() { app.LogOf = "" }
	c.OnShortcut(0, ui.KeyEscape, closeLog)
	c.OnShortcut(0, ui.KeyBack, closeLog)
	bar := c.TitleBar()
	app.tell(c, name+"的日志")
	ui.Row(c).Padding(max(bar.Height, 28)+4, pagePad-8, 6).Gap(6).AlignItems(ui.Center).DragWindow().Children(func() {
		iconButton(c, iconChevronLeft, 18, p.muted, "返回").OnClick(closeLog)
		ui.Text(c, name+"的日志").FontSize(20).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(1)
	})
	if len(lines) == 0 {
		lines = []string{"还没有日志"}
	}
	ui.Scroll(c.Key("log-"+id)).Grow(1).Padding(4, pagePad, 24).Children(func() {
		for i, l := range lines {
			ui.Text(c.Key(i), l).FontSize(12).TextColor(p.text).Selectable()
		}
	})
}
