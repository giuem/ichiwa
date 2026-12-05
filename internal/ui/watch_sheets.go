package ui

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/source"
)

// touchSheets shows the sheet asked for over the player, and lets the
// others go as they close.
func (app *App) touchSheets(c *ui.Context, w *Watching) {
	t := touchOf(w)
	asked := t.sheet
	for k := range t.open {
		t.open[k] = k != int(noSheet) && touchSheet(k) == asked
	}
	app.episodeSheet(c, w)
	app.speedSheet(c, w)
	app.moreSheet(c, w)
	app.danmakuSheet(c, w)
	// Closed by a drag, a tap beside it or back, unless it opened another.
	if t.sheet == asked && !t.open[asked] {
		t.sheet = noSheet
	}
}

// episodeSheet is the drama on a phone: its seasons, its episodes, which a
// tap plays, then its synopsis and what is like it.
func (app *App) episodeSheet(c *ui.Context, w *Watching) {
	t := touchOf(w)
	detents := []float32{0.6, 0.92}
	if t.tall {
		detents = []float32{0.92, 0.6}
	}
	bg := app.pal.panel
	mobile.Sheet(c, &t.open[episodesSheet], mobile.SheetOptions{Detents: detents, Background: &bg, Label: "选集"}, func() {
		ui.Scroll(c.Key("episode-sheet")).Grow(1).Padding(6, 20, 24).Gap(24).Children(func() {
			app.seasonRow(c, w)
			if w.Detail != nil {
				app.episodes(c, w)
			}
			app.about(c, w)
			app.related(c, w)
		})
	})
}

// speedSheet chooses the speed.
func (app *App) speedSheet(c *ui.Context, w *Watching) {
	actions := make([]mobile.Action, 0, len(core.SpeedSteps))
	for _, s := range core.SpeedSteps {
		label := fmt.Sprintf("%gx", s)
		if s == app.Lib.Speed {
			label += " ✓"
		}
		actions = append(actions, mobile.Action{Label: label, OnTap: func() { w.SetSpeed(s) }})
	}
	mobile.ActionSheet(c, &touchOf(w).open[speedSheet], mobile.ActionSheetOptions{Title: "播放速度", Cancel: "取消"}, actions...)
}

// moreSheet holds the settings of the player that ⋯ opens: the speed, how
// the picture fills the screen, the sleep timer, autoplay, playing in the
// background and the danmaku.
func (app *App) moreSheet(c *ui.Context, w *Watching) {
	t := touchOf(w)
	p := app.pal
	_, height := c.Size()
	_, _, bottom, _ := c.SafeArea()
	fill := app.fillChoice(c, w)
	// The grabber, the speeds, the sleep timer, autoplay, playing in the
	// background and the padding; the fill and the danmaku where they show.
	need := float32(322) + bottom
	if fill != "" {
		need += 80
	}
	if w.Has(source.CapDanmaku) {
		need += 104
	}
	bg := p.panel
	mobile.Sheet(c, &t.open[moreSheet], mobile.SheetOptions{Detents: []float32{min(need/max(height, 1), 0.9)}, Background: &bg, Label: "更多"}, func() {
		ui.Scroll(c.Key("more-sheet")).Grow(1).Padding(6, 0, 16).Gap(20).Children(func() {
			app.chipSetting(c, "倍速", len(core.SpeedSteps), func(i int) (string, bool) {
				s := core.SpeedSteps[i]
				return fmt.Sprintf("%gx", s), s == app.Lib.Speed
			}, func(i int) { w.SetSpeed(core.SpeedSteps[i]) })
			if fill != "" {
				fills := []struct{ label, value string }{{"完整显示", "contain"}, {"填充屏幕", "cover"}}
				app.chipSetting(c, "画面", len(fills), func(i int) (string, bool) {
					return fills[i].label, fills[i].value == fill
				}, func(i int) {
					app.Lib.Fill = fills[i].value
					app.Lib.MarkDirty()
				})
			}
			app.chipSetting(c, "定时停止", len(core.SleepOptions), func(i int) (string, bool) {
				o := core.SleepOptions[i]
				return o.Label, app.SleepMins == o.Mins
			}, func(i int) {
				o := core.SleepOptions[i]
				app.SetSleep(o.Mins)
				app.Toast = ternary(o.Mins == 0, "已关闭定时停止", "定时停止："+o.Label)
			})
			ui.Column(c).Margin(0, 16).Radius(12).Background(p.surface).Clip().Children(func() {
				auto := app.Lib.Autoplay
				if app.switchRow(c.Key("autoplay"), "自动连播", "播完自动播放下一集", &auto) {
					w.ToggleAutoplay()
				}
				ui.Divider(c).Margin(0, 0, 0, 16)
				background := app.Lib.Background
				if app.switchRow(c.Key("background"), "后台播放", "锁屏或切到其他应用时继续播放", &background) {
					w.ToggleBackground()
				}
				if w.Has(source.CapDanmaku) {
					ui.Divider(c).Margin(0, 0, 0, 16)
					dm := app.Lib.Danmaku
					if app.switchRow(c.Key("danmaku"), "弹幕", "", &dm) {
						w.ToggleDanmaku()
					}
					ui.Divider(c).Margin(0, 0, 0, 16)
					row := mobile.ListRow(c.Key("dm-settings"), mobile.RowOptions{Title: "弹幕设置", Disclosure: true})
					if row.Clicked() {
						t.sheet = danmakuSheet
					}
				}
			})
		})
	})
}

// fillChoice is how the picture fills a phone held upright, for the
// settings to show as chosen: the user's choice, or what the video's
// shape gives. It is "" where the choice changes nothing: on a stage, and
// for a wide video, which shows whole in its band.
func (app *App) fillChoice(c *ui.Context, w *Watching) string {
	width, height := c.Size()
	if playerLayoutFor(app.form, width, height, touchOf(w).landscape) != playerUpright {
		return ""
	}
	vw, vh := 0, 0
	if p := w.Player; p != nil && p.Ready() {
		vw, vh = p.Size()
	}
	if wideVideo(vw, vh) {
		return ""
	}
	if app.Lib.Fill != "" {
		return app.Lib.Fill
	}
	return ternary(fillFor("", vw, vh, width, height) == ui.Cover, "cover", "contain")
}

// chipSetting is a setting of a few options in a row of chips, under its
// name: option says the label of each and whether it is the one chosen,
// and choose chooses it.
func (app *App) chipSetting(c *ui.Context, name string, n int, option func(i int) (string, bool), choose func(i int)) {
	p := app.pal
	ui.Column(c.Key(name)).Gap(10).Children(func() {
		ui.Text(c, name).FontSize(13).FontWeight(600).TextColor(p.muted).Padding(0, 20)
		ui.ScrollHorizontal(c.Key("chips")).Padding(0, 20).Children(func() {
			choices(c, name).Gap(8).Children(func() {
				for i := range n {
					label, on := option(i)
					chip := app.chip(c.Key(i), label, on).Height(36).PaddingX(16).Shrink(0)
					if radio(chip, on).Label(label).Clicked() && !on {
						choose(i)
					}
				}
			})
		})
	})
}

// switchRow is a row of a setting turned on or off, with what it does
// under its name; it tells whether a tap turned it.
func (app *App) switchRow(c *ui.Context, name, note string, on *bool) bool {
	p := app.pal
	changed := false
	ui.Row(c).MinHeight(52).Padding(8, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(15).TextColor(p.text)
			if note != "" {
				ui.Text(c, note).FontSize(12).TextColor(p.muted)
			}
		})
		changed = mobile.Switch(c.Key("switch"), on).Label(name).Changed()
	})
	return changed
}

// danmakuSheet holds the danmaku settings on a phone.
func (app *App) danmakuSheet(c *ui.Context, w *Watching) {
	_, height := c.Size()
	_, _, bottom, _ := c.SafeArea()
	bg := app.pal.panel
	mobile.Sheet(c, &touchOf(w).open[danmakuSheet], mobile.SheetOptions{Detents: []float32{min((330+bottom)/max(height, 1), 0.9)}, Background: &bg, Label: "弹幕设置"}, func() {
		ui.Scroll(c.Key("dm-sheet")).Grow(1).Padding(6, 20, 16).Gap(18).Children(func() {
			app.danmakuControls(c)
		})
	})
}
