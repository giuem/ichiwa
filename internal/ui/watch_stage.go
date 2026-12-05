package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/source"
)

// seekFlash is how long a double tap's seek shows.
const seekFlash = 700 * time.Millisecond

// touchStage is the stage of a touch screen: a tablet's, beside the
// panel, or a phone's on its side, which fills the screen. A tap shows or
// hides the controls, which go after a while as the video plays; a double
// tap on a side seeks; a hold plays it at the boost's rate. A phone's
// swipes up and down go from episode to episode.
func (app *App) touchStage(c *ui.Context, w *Watching, playing, full bool) {
	t := touchOf(w)
	now := c.Now()
	top, right, bottom, left := c.SafeArea()
	_, height := c.Size()
	short := height < shortStage
	panel := w.Panel && !full && app.panelRoom(c)
	if panel {
		right = 0 // the panel takes the edge
	}
	stage := ui.Column(c.Key("stage")).Grow(1).Background(black)
	since := now.Sub(t.chromeAt)
	shown := stageChrome(t.chromeOn, playing, since) || w.Drawer || t.sheet != noSheet || w.Dragging || stage.FocusWithin()
	if shown && playing && since < chromeLinger {
		c.After(chromeLinger - since) // the controls go on time
	}
	show := stage.AnimateTo("chrome", boolf(shown), ui.Animation{Duration: 200 * time.Millisecond, NonMotion: true})
	// Using the controls keeps them.
	keep := func(e ui.Element) {
		if e.PressedInside() {
			t.chromeOn, t.chromeAt = true, now
		}
	}
	stage.Children(func() {
		pic := ui.Box(c.Key("picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(-1).Label("画面").
			Description(ternary(short, "轻点显示或隐藏控制，双击两侧快退快进，按住2倍速，上滑下一集", "轻点显示或隐藏控制，双击两侧快退快进，按住2倍速"))
		app.pictureGestures(c, w, pic, false)
		// A phone on its side swipes from episode to episode, as upright.
		y := float32(0)
		if short {
			hasPrev, hasNext := w.Detail != nil && w.Index > 0, w.Detail != nil && w.HasNext()
			y = app.swipeOffset(c, w, pic, height, hasPrev, hasNext)
			pic.Translate(0, y)
		}
		pic.Children(func() {
			if y > 0.5 {
				app.neighbor(c, w, -1, height)
			}
			if y < -0.5 {
				app.neighbor(c, w, 1, height)
			}
			vw, vh := 0, 0
			if w.Player != nil {
				ui.Video(c, rawPlayer(w.Player)).Fill().Fit(ui.Contain)
				if w.Player.Ready() {
					vw, vh = w.Player.Size()
				}
			}
			// The comments fly over the picture, not the bars beside it.
			b := pic.Bounds()
			at := shownRect(ui.Rect{W: b.W, H: b.H}, vw, vh, ui.Contain)
			ui.Box(c.Key("dm")).Absolute().Left(at.X).Top(at.Y).Width(at.W).Height(at.H).PassThrough().Children(func() {
				app.danmakuLayer(c, w)
			})
			if w.Player == nil || !w.Player.Ready() {
				if bmp := app.posters.Get(w.SourceID, w.Show.Image); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Opacity(0.3).Blur(40)
				}
			}
			// The paused glyph gives way to the play button of the controls.
			idle := w.DetailErr == "" && w.Err == "" && !w.Loading && !w.Halt && !w.Ended
			if !(idle && shown) {
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(14).PassThrough().Children(func() {
					app.stageMessage(c, w)
				})
			}
			if t.seekBy != 0 && now.Sub(t.seekAt) < seekFlash {
				c.After(seekFlash - now.Sub(t.seekAt))
				seekBadge(c, t.seekBy)
			}
		})
		app.boostPill(c, w, top+topBarHeight+16)

		// The top bar.
		bar := ui.Row(c.Key("bar")).Padding(top+6, right+10, 28, left+6).Gap(4).AlignItems(ui.Center).
			Gradient(ui.RGBA(0, 0, 0, 0.65), ui.Transparent, 180).Opacity(show).PassThrough().Hidden(show < 0.01)
		keep(bar)
		bar.Children(func() {
			if symbolButton(c.Key("back"), "chevron.left", 19, white, "返回").Size(44, 44).Clicked() {
				app.touchBack(w, height, now)
			}
			ui.Column(c).Grow(1).Gap(1).PassThrough().Children(func() {
				ui.Text(c, w.Show.Title).FontSize(15).Bold().TextColor(white).SingleLine().Role(ui.RoleHeading).Level(1)
				if w.Detail != nil {
					ui.Text(c, fmt.Sprintf("第%d集 · 共%d集", w.Index+1, len(w.Detail.Episodes))).FontSize(11.5).TextColor(white.Alpha(0.65))
				}
			})
			if !full && app.panelRoom(c) && symbolButton(c.Key("panel"), "sidebar.right", 18, white, "选集面板").Size(44, 44).Expanded(w.Panel).Clicked() {
				w.Panel, w.Unpin = !w.Panel, false
			}
			if symbolButton(c.Key("more"), "ellipsis", 19, white, "更多").Size(44, 44).Clicked() {
				t.sheet = moreSheet
			}
		})

		// The play button and the seeks of ten seconds, in the middle of a
		// tablet's stage.
		mid := ui.Row(c.Key("mid")).Grow(1).Center().Gap(36).PassThrough().Opacity(show).Hidden(show < 0.01)
		keep(mid)
		mid.Children(func() {
			if short || w.Player == nil || w.Err != "" || w.Halt || w.Ended {
				return
			}
			if symbolButton(c.Key("back10"), "gobackward.10", 32, white, "快退10秒").Clicked() {
				w.SeekBy(-10)
			}
			pb := ui.ButtonBase(c.Key("play")).Size(72, 72).Radius(999).Center().Material(glass.Glass{Style: glass.Clear}).
				Label(ternary(playing, "暂停", "播放"))
			pb.Children(func() { playPause(c, pb, playing, 30) })
			if pb.Clicked() {
				w.TogglePlay()
			}
			if symbolButton(c.Key("fwd10"), "goforward.10", 32, white, "快进10秒").Clicked() {
				w.SeekBy(10)
			}
		})

		// The controls along the bottom.
		width, _ := c.Size()
		bottomBar := ui.Column(c.Key("controls")).Padding(36, right+16, bottom+8, left+16).Gap(2).
			Gradient(ui.Transparent, ui.RGBA(0, 0, 0, 0.75), 180).Opacity(show).PassThrough().Hidden(show < 0.01)
		keep(bottomBar)
		bottomBar.Children(func() {
			app.touchProgress(c, w, 0)
			ui.Row(c).Gap(2).AlignItems(ui.Center).PassThrough().Children(func() {
				hasPrev := w.Detail != nil && w.Index > 0
				next, nextSeason := w.NextSeason()
				nextSeason = nextSeason && next.IsAvailable() && w.LastEpisode()
				hasNext := w.Detail != nil && w.Index+1 < len(w.Detail.Episodes) || nextSeason
				if symbolButton(c.Key("prev"), "backward.end.fill", 17, white, "上一集").Size(44, 44).Disabled(!hasPrev).Clicked() {
					w.Step(-1)
				}
				if short {
					pb := roundButton(c.Key("play-small"), 22, white, ternary(playing, "暂停", "播放")).Size(44, 44)
					pb.Children(func() { playPause(c, pb, playing, 22) })
					if pb.Clicked() {
						w.TogglePlay()
					}
				}
				if symbolButton(c.Key("next"), "forward.end.fill", 17, white, ternary(nextSeason, "下一季", "下一集")).Size(44, 44).Disabled(!hasNext).Clicked() {
					w.Step(1)
				}
				if pl := w.Player; pl != nil {
					ui.Row(c).Gap(4).Margin(0, 0, 0, 6).PassThrough().Children(func() {
						ui.Text(c, fmtTime(w.Seek)).FontSize(13).FontWeight(500).TextColor(white).NoWrap()
						ui.Text(c, "/ "+fmtTime(pl.Duration().Seconds())).FontSize(13).TextColor(white.Alpha(0.55)).NoWrap()
					})
				}
				ui.Spacer(c).PassThrough()
				sp := ui.ButtonBase(c.Key("speed")).Height(44).MinWidth(44).PaddingX(8).Center().Label("播放速度").
					Value(fmt.Sprintf("%g倍", app.Lib.Speed))
				sp.Children(func() { ui.Text(c, fmt.Sprintf("%gx", app.Lib.Speed)).FontSize(14).Bold().TextColor(white) })
				if sp.Clicked() {
					t.sheet = speedSheet
				}
				if w.Has(source.CapDanmaku) {
					on := app.Lib.Danmaku
					if symbolButton(c.Key("dm"), ternary(on, "text.bubble.fill", "text.bubble"), 17, ternary(on, app.pal.accent, white), "弹幕").Size(44, 44).
						Role(ui.RoleToggleButton).Checked(on).Clicked() {
						w.ToggleDanmaku()
					}
				}
				if core.DrawerFits(width, full) && w.Detail != nil {
					eps := ui.ButtonBase(c.Key("eps")).Height(44).PaddingX(8).Center().Label("选集").Expanded(w.Drawer)
					eps.Children(func() {
						ui.Text(c, "选集").FontSize(14).FontWeight(600).TextColor(ternary(w.Drawer, app.pal.accent, white))
					})
					if eps.Clicked() {
						w.ToggleEpisodes(width, full)
					}
				}
				leave := t.landscape || short
				fs := ternary(full, "arrow.down.right.and.arrow.up.left", "arrow.up.left.and.arrow.down.right")
				if symbolButton(c.Key("full"), fs, 16, white, ternary(full, ternary(leave, "竖屏观看", "退出全屏"), "全屏")).Size(44, 44).Clicked() {
					app.toggleTouchFull(w, height, now)
				}
			})
		})

		if w.Drawer {
			app.touchDrawer(c, w, width, top, right, bottom)
		}
	})
}

// seekBadge shows a double tap's seek of by seconds on its side.
func seekBadge(c *ui.Context, by int) {
	row := ui.Row(c).Absolute().Top(0).Bottom(0).Width(160).AlignItems(ui.Center).Justify(ui.Center).PassThrough()
	if by < 0 {
		row.Left(24)
	} else {
		row.Right(24)
	}
	row.Children(func() {
		ui.Column(c).Size(96, 96).Radius(999).Center().Gap(4).Material(glass.Glass{Style: glass.Clear}).Children(func() {
			sfIcon(c, ternary(by < 0, "gobackward.10", "goforward.10")).Size(26).Color(white)
			ui.Text(c, fmt.Sprintf("%+d秒", by)).FontSize(12).FontWeight(600).TextColor(white)
		})
	})
}

// touchDrawer shows the episodes over the picture on a touch screen, clear
// of the edge's inset; a tap beside it closes it.
func (app *App) touchDrawer(c *ui.Context, w *Watching, width, top, right, bottom float32) {
	p := app.pal
	if ui.Box(c.Key("drawer-scrim")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Label("关闭选集").Clicked() {
		w.Drawer = false
	}
	ui.Column(c.Key("drawer")).Absolute().Top(0).Right(0).Bottom(0).Width(min(core.PanelWidth+right, width-24)).
		Background(p.panel).Shadow(-24, 0, 60, 0, p.shade).Children(func() {
		ui.Scroll(c.Key("drawer-list")).Grow(1).Padding(top+16, right+20, bottom+20, 20).Gap(24).Children(func() {
			app.seasonRow(c, w)
			app.episodes(c, w)
		})
	})
}
