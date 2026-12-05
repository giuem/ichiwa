package ui

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strings"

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
			ui.Box(c).Size(24, 24).Radius(7).Center().Background(p.accentSoft).Children(func() {
				ui.Icon(c, iconPlus).Size(14, 14).TextColor(p.accent)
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
	b := ui.ButtonBase(c.Key("source")).Height(46).PaddingX(10).Gap(10).Radius(12).AlignItems(ui.Center).Justify(ui.Start).
		Label("片源："+name).Description("切换片源").Border(1, p.hairline).Margin(0, 0, 4)
	card := ternary(p.dark, p.panel, p.elevated.Alpha(0.7))
	pressable(b, card, card.Mix(p.text, 0.05), 0.98)
	acct := app.Account(app.Src)
	if acct != nil {
		b.Height(52).Label("片源：" + name + "，已登录：" + acct.Name)
	}
	if app.NeedsSetup(app.Src) {
		b.Label("片源：" + name + "，" + plugin.SetupMessage)
	}
	b.Children(func() {
		app.sourceIcon(c, info, 28)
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
	pad := float32(40)
	if app.form.touch() {
		pad = app.m().pagePad
	} else {
		ui.Box(c).Height(max(c.TitleBar().Height, 28) + 10).DragWindow()
	}
	ui.Column(c).Grow(1).Center().Gap(10).Padding(40, pad, 40+app.tabClear).Children(func() {
		app.emblem(c, iconFilm)
		ui.Text(c, title).FontSize(16).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(1)
		ui.Text(c, text).FontSize(13).TextColor(p.muted).TextAlign(ui.Center).MaxWidth(420)
		ui.Row(c).Gap(10).Margin(10, 0, 0).Children(func() {
			if legacy {
				busy := st.Preparing != "" || st.Installing
				app.button(c.Key("legacy"), pillPrimary, nil, ternary(busy, "正在检查…", "安装红果短剧")).Disabled(st.Busy()).OnClick(app.InstallLegacy)
				app.button(c, pillSecondary, nil, "管理片源").OnClick(func() { app.Go(core.PageSources) })
			} else {
				app.button(c, pillPrimary, nil, "管理片源").OnClick(func() { app.Go(core.PageSources) })
			}
		})
		// Without the index, the list below tells so, and how to try again.
		if legacy && st.PrepareErr != "" && st.Index != nil {
			ui.Text(c, st.PrepareErr).FontSize(12.5).TextColor(p.accent).Role(ui.RoleAlert).TextAlign(ui.Center).MaxWidth(420)
		}
		if none {
			list := ui.Column(c).Gap(10).Margin(24, 0, 0).MaxWidth(520)
			if app.form.touch() {
				list.AlignSelf(ui.Stretch)
			} else {
				list.Width(520)
			}
			list.Children(func() {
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

// logLine is a line of a plugin's log, its time and level apart; the
// lines after the first of an entry have neither, and its level.
type logLine struct {
	time, level, text string
	more              bool
}

// parseLog splits the lines of a log, as plugin.LogEntry writes them.
func parseLog(lines []string) []logLine {
	out := make([]logLine, 0, len(lines))
	level := ""
	for _, l := range lines {
		t, rest, ok := strings.Cut(l, " [")
		lv, text, ok2 := strings.Cut(rest, "] ")
		if !ok || !ok2 || len(t) != len("15:04:05.000") || strings.ContainsRune(lv, ' ') {
			out = append(out, logLine{level: level, text: l, more: true})
			continue
		}
		level = lv
		out = append(out, logLine{time: t, level: lv, text: text})
	}
	return out
}

// logLevelColor is the color of the level of a line of a log.
func (app *App) logLevelColor(level string) ui.Color {
	p := app.pal
	switch level {
	case "error":
		return p.accent
	case "warn":
		return ui.Oklch(0.72, 0.16, 65)
	case "debug", "host":
		return p.faint
	}
	return p.muted
}

// logPage shows the log of the source id as it grows: the newest lines,
// colored by level, following the end unless scrolled up from it.
func (app *App) logPage(c *ui.Context, id string) {
	p := app.pal
	st := &app.src
	raw, ok := app.LogLines(id, logPageLines)
	if !ok {
		app.LogOf = ""
		return
	}
	_ = app.Dev.LogGen // it changes as lines come, redrawing them
	name := app.SourceName(id)
	closeLog := func() { app.LogOf = "" }
	c.OnShortcut(0, ui.KeyEscape, closeLog)
	c.OnShortcut(0, ui.KeyBack, closeLog)
	sc := &st.logScroll
	if st.logOf != id {
		st.logOf, st.logProblems = id, false
		*sc = ui.ScrollState{Y: math.MaxFloat32}
	} else if sc.Y >= sc.MaxY-24 {
		sc.Y = math.MaxFloat32
	}
	lines := parseLog(raw)
	problems := 0
	for _, l := range lines {
		if !l.more && (l.level == "error" || l.level == "warn") {
			problems++
		}
	}
	shown := lines
	if st.logProblems {
		shown = slices.DeleteFunc(slices.Clone(lines), func(l logLine) bool { return l.level != "error" && l.level != "warn" })
	}
	title := name + "的日志"
	services := c.Services()
	levels := func() {
		choices(c.Key("levels"), "显示").Gap(ternary[float32](app.form.touch(), 8, 4)).Children(func() {
			for i, label := range []string{"全部", fmt.Sprintf("警告和错误 %d", problems)} {
				on := st.logProblems == (i == 1)
				if radio(app.pageChip(c.Key(i), label, on), on).Clicked() && !on {
					st.logProblems = i == 1
				}
			}
		})
	}
	tools := func() {
		// A phone's bar has no room for them: they go under the title.
		if !app.form.touch() {
			levels()
		}
		b := app.barButton(c.Key("copy"), iconCopy, 15, "复制日志").Disabled(len(raw) == 0)
		if b.Clicked() {
			services.WriteClipboard(strings.Join(raw, "\n"))
			app.Toast = "已复制日志"
		}
	}
	app.scrollPage(c, "log-"+id, sc, title, func() {
		app.barButton(c, iconChevronLeft, 18, "返回").OnClick(closeLog)
	}, tools, nil, func() {
		app.largeTitle(c, "", title, fmt.Sprintf("最新的 %d 行，有新内容时自动滚到底部", len(raw)))
		if app.form.touch() {
			ui.Box(c).Margin(-8, 0, 12).Children(levels)
		}
		if len(shown) == 0 {
			ui.Text(c, ternary(len(raw) == 0, "还没有日志", "没有警告和错误")).FontSize(13).TextColor(p.muted).Padding(40, 0).AlignSelf(ui.Center)
			return
		}
		ui.Column(c).Padding(10, 0).Radius(12).Background(p.surface).Border(0.5, p.hairline).Children(func() {
			for i, l := range shown {
				row := ui.Row(c.Key(i)).Gap(10).Padding(1.5, 14).AlignItems(ui.Start)
				if l.level == "error" && !l.more {
					row.Background(p.accent.Alpha(0.07))
				}
				row.Children(func() {
					ui.Text(c, l.time).Font("monospace").FontSize(11.5).TextColor(p.faint).Width(88).Shrink(0).SingleLine()
					ui.Text(c, ternary(l.more, "", l.level)).Font("monospace").FontSize(11.5).FontWeight(600).
						TextColor(app.logLevelColor(l.level)).Width(40).Shrink(0).SingleLine()
					ui.Text(c, l.text).Font("monospace").FontSize(11.5).LineHeight(1.45).TextColor(ternary(l.level == "error", p.accent, p.text)).
						Grow(1).Shrink(1).MinWidth(0).Selectable()
				})
			}
		})
	})
}
