package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/source"
)

// settle is how the episodes go to rest once the finger lifts.
var settle = ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond}}

// uprightPlayer is the player of a phone held upright: the video fills
// the screen, edge to edge, with its controls over it, and a finger swipes
// up to the next episode and down to the one before, the episodes
// following it.
func (app *App) uprightPlayer(c *ui.Context, w *Watching, playing bool) {
	width, height := c.Size()
	hasPrev := w.Detail != nil && w.Index > 0
	hasNext := w.Detail != nil && w.HasNext()
	ui.Box(c.Key("upright")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(black).Clip().Children(func() {
		track := ui.Box(c.Key("track")).Absolute().Top(0).Left(0).Width(width).Height(height)
		y := app.swipeOffset(c, w, track, height, hasPrev, hasNext)
		track.Translate(0, y).Children(func() {
			if y > 0.5 && hasPrev {
				app.neighbor(c, w, -1, height)
			}
			if y < -0.5 && hasNext {
				app.neighbor(c, w, 1, height)
			}
			app.uprightPane(c, w, playing, width, height)
		})
	})
	app.touchSheets(c, w)
}

// swipeOffset is how far up or down the episodes show: following the
// finger, rubber-banded where there is no episode that way, then settling
// once it lifts, on the episode it went to, which starts as it arrives.
func (app *App) swipeOffset(c *ui.Context, w *Watching, track ui.Element, height float32, hasPrev, hasNext bool) float32 {
	t := touchOf(w)
	if t.peek != 0 {
		return track.Jump("swipe", t.peek)
	}
	if g := &t.pic; g.phase == gestureSwipe {
		d := g.dy
		if d > 0 && !hasPrev || d < 0 && !hasNext {
			d = rubberBand(d, height)
		}
		return track.Jump("swipe", d)
	}
	to := -float32(t.swipeTo) * height
	y := track.AnimateTo("swipe", to, settle)
	if t.swipeTo != 0 && abs(y-to) < 0.5 {
		w.Step(t.swipeTo)
		t.swipeTo = 0
		y = track.Jump("swipe", 0)
	}
	return y
}

// endSwipe settles the episodes as the finger lifts dy from where it
// landed, at vy: on the next episode or the one before, or back, saying
// why at the ends.
func (app *App) endSwipe(w *Watching, dy, vy, height float32) {
	t := touchOf(w)
	step := swipeStep(dy, vy, height)
	switch {
	case step < 0 && (w.Detail == nil || w.Index == 0):
		app.Toast, step = "已经是第一集", 0
	case step > 0 && (w.Detail == nil || !w.HasNext()):
		app.Toast, step = endToast(w), 0
	}
	t.swipeTo = step
}

// endToast says why nothing follows the last episode: a season to come, or
// the end of the drama.
func endToast(w *Watching) string {
	if next, ok := w.NextSeason(); ok && !next.IsAvailable() {
		return seasonLine(next)
	}
	return "已经是最后一集"
}

// neighbor is the episode above (-1) or below (1) the one playing, which a
// swipe brings: its poster dimmed, its name over it, as it loads.
func (app *App) neighbor(c *ui.Context, w *Watching, step int, height float32) {
	label, name := "上一集", ""
	if step > 0 {
		label = "下一集"
	}
	switch {
	case step < 0:
		name = fmt.Sprintf("第%d集", w.Index)
	case !w.LastEpisode():
		name = fmt.Sprintf("第%d集", w.Index+2)
	default:
		next, _ := w.NextSeason()
		label, name = "下一季", next.Title
	}
	ui.Box(c.Key(fmt.Sprintf("neighbor%d", step))).Absolute().Left(0).Right(0).Top(float32(step) * height).Height(height).
		Background(black).Clip().AccessHidden(true).Children(func() {
		if bmp := app.posters.Get(w.SourceID, w.Show.Image); bmp != nil {
			ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Opacity(0.3).Blur(40)
		}
		// Its name near the edge it comes from, to show early in the swipe.
		at := ui.Column(c).Absolute().Left(0).Right(0).AlignItems(ui.Center).Gap(8)
		if step > 0 {
			at.Top(height * 0.16)
		} else {
			at.Bottom(height * 0.16)
		}
		at.Children(func() {
			ui.Text(c, label).FontSize(13).TextColor(white.Alpha(0.6))
			ui.Text(c, name).FontSize(24).Bold().TextColor(white)
		})
	})
}

// pictureBox is where a phone held upright shows a video vw×vh on a screen
// width×height: the whole screen, or, for a wide video, a band a little
// above the middle, between the top bar, which ends at barEnd, and the
// pill under the band, which ends above the controls along the bottom,
// from controls down, as far as there is room.
func pictureBox(vw, vh int, width, height, barEnd, controls float32) ui.Rect {
	if !wideVideo(vw, vh) {
		return ui.Rect{W: width, H: height}
	}
	h := width * float32(vh) / float32(vw)
	y := height*0.42 - h/2
	if controls > 0 {
		y = min(y, controls-pillRoom-h)
	}
	return ui.Rect{Y: max(y, barEnd), W: width, H: h}
}

// pillRoom is the room under a wide video's band for the pill that turns
// the player on its side.
const pillRoom = 62

// shownRect is where a video vw×vh shows in box, fitted as fit.
func shownRect(box ui.Rect, vw, vh int, fit ui.Fit) ui.Rect {
	if fit != ui.Contain || vw <= 0 || vh <= 0 {
		return box
	}
	k := min(box.W/float32(vw), box.H/float32(vh))
	w, h := float32(vw)*k, float32(vh)*k
	return ui.Rect{X: box.X + (box.W-w)/2, Y: box.Y + (box.H-h)/2, W: w, H: h}
}

// topBarHeight is the height of the bar of the back button and ⋯, and
// controlsPad the room the shade over the controls along the bottom takes
// above them.
const (
	topBarHeight = 44
	controlsPad  = 60
)

// uprightPane is the episode playing: the picture, which a tap plays or
// pauses, a hold speeds up and a swipe leaves, and the controls over it.
func (app *App) uprightPane(c *ui.Context, w *Watching, playing bool, width, height float32) {
	t := touchOf(w)
	top, _, bottom, _ := c.SafeArea()
	vw, vh := 0, 0
	if p := w.Player; p != nil && p.Ready() {
		vw, vh = p.Size()
	}
	u := uiOf(w)
	controls := u.controls.Bounds(c)
	box := pictureBox(vw, vh, width, height, top+topBarHeight+8, ternary(controls.H > 0, controls.Y+controlsPad, 0))
	wide := wideVideo(vw, vh)
	fit := fillFor(ternary(wide, "contain", app.Lib.Fill), vw, vh, box.W, box.H)
	shown := shownRect(box, vw, vh, fit)
	scrubbing := w.Dragging

	pane := ui.Box(c.Key("pane")).Absolute().Top(0).Left(0).Width(width).Height(height)
	pane.Children(func() {
		pic := ui.Box(c.Key("picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Label("画面").
			Description(ternary(playing, "轻点暂停，按住2倍速，上滑下一集", "轻点播放，上滑下一集"))
		app.pictureGestures(c, w, pic, true)
		pic.Children(func() {
			if w.Player == nil || !w.Player.Ready() {
				if bmp := app.posters.Get(w.SourceID, w.Show.Image); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Opacity(0.3).Blur(40)
				}
			}
			ui.Box(c).Absolute().Left(box.X).Top(box.Y).Width(box.W).Height(box.H).PassThrough().Children(func() {
				if w.Player != nil {
					ui.Video(c, rawPlayer(w.Player)).Fill().Fit(fit)
				}
			})
			// The comments fly over the picture, under the top bar.
			dmTop := max(shown.Y, top+topBarHeight)
			ui.Box(c.Key("dm")).Absolute().Left(shown.X).Width(shown.W).Top(dmTop).Height(shown.Y + shown.H - dmTop).PassThrough().Children(func() {
				app.danmakuLayer(c, w)
			})
		})

		show := pane.AnimateTo("chrome", boolf(!scrubbing && t.sheet == noSheet), ui.Animation{Duration: 200 * time.Millisecond, NonMotion: true})
		ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(14).Padding(0, 24).PassThrough().Opacity(max(show, boolf(w.Err != "" || w.DetailErr != ""))).Children(func() {
			app.stageMessage(c, w)
		})
		if wide && w.Err == "" && w.DetailErr == "" && !w.Halt && !w.Ended {
			ui.Box(c).Absolute().Left(0).Right(0).Top(box.Y + box.H + 18).Center().PassThrough().Opacity(show).Children(func() {
				b := glassPill(c.Key("to-landscape"), "arrow.up.left.and.arrow.down.right", "全屏观看")
				if b.Clicked() {
					t.turn(true, c.Now())
				}
			})
		}

		// The top bar: back, and what ⋯ holds.
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(top+topBarHeight+40).PassThrough().Opacity(show).
			Gradient(ui.RGBA(0, 0, 0, 0.45), ui.Transparent, 180)
		ui.Row(c.Key("top-bar")).Absolute().Top(top).Left(0).Right(0).Height(topBarHeight).Padding(0, 6).Gap(2).AlignItems(ui.Center).PassThrough().Opacity(show).Children(func() {
			if symbolButton(c.Key("back"), "chevron.left", 19, white, "返回").Size(44, 44).Clicked() {
				app.CloseWatch()
			}
			ui.Spacer(c).PassThrough()
			if s := app.Lib.Speed; s != 1 {
				b := ui.ButtonBase(c.Key("speed-chip")).Height(26).PaddingX(9).Radius(999).Center().Margin(0, 4, 0, 0).
					Label("播放速度").Value(fmt.Sprintf("%g倍", s)).Material(glass.Glass{Style: glass.Clear})
				b.Children(func() { ui.Text(c, fmt.Sprintf("%gx", s)).FontSize(12.5).Bold().TextColor(white) })
				if b.Clicked() {
					t.sheet = speedSheet
				}
			}
			if wide && symbolButton(c.Key("rotate"), "rotate.right", 18, white, "横屏观看").Size(44, 44).Clicked() {
				t.turn(true, c.Now())
			}
			if symbolButton(c.Key("more"), "ellipsis", 19, white, "更多").Size(44, 44).Clicked() {
				t.sheet = moreSheet
			}
		})

		app.boostPill(c, w, top+topBarHeight+8)
		if scrubbing && w.Player != nil {
			dur := w.Player.Duration().Seconds()
			ui.Row(c).Absolute().Left(0).Right(0).Top(height*0.62).Justify(ui.Center).Gap(10).PassThrough().TextShadow(0, 1, 8, ui.RGBA(0, 0, 0, 0.6)).Children(func() {
				ui.Text(c, fmtTime(w.Seek)).FontSize(34).Bold().TextColor(white).NoWrap()
				ui.Text(c, "/ "+fmtTime(dur)).FontSize(34).TextColor(white.Alpha(0.55)).NoWrap()
			})
		}

		// Along the bottom: the rail, the drama and the episode, the
		// progress and the bar of the episodes.
		ui.Column(c.Key("bottom")).Absolute().Left(0).Right(0).Bottom(0).Padding(controlsPad, 0, bottom).PassThrough().Bind(&u.controls).
			Gradient(ui.Transparent, ui.RGBA(0, 0, 0, 0.6*show), 180).Children(func() {
			ui.Column(c).Gap(14).PassThrough().Opacity(show).Children(func() {
				app.rail(c, w)
				app.uprightInfo(c, w)
			})
			app.touchProgress(c, w, 16)
			app.episodesBar(c, w, show)
		})
	})
}

// glassPill is a pill of clear glass over a video, with a symbol.
func glassPill(c *ui.Context, symbol, label string) ui.Element {
	b := ui.ButtonBase(c).Height(36).PaddingX(16).Gap(7).Radius(999).AlignItems(ui.Center).Label(label).
		Material(glass.Glass{Style: glass.Clear})
	b.Children(func() {
		sfIcon(c, symbol).Size(14).Color(white)
		ui.Text(c, label).FontSize(14).FontWeight(600).TextColor(white).SingleLine()
	})
	return b
}

// boostPill says the video plays at the boost's rate, near the top, y
// down: while a finger or the right arrow holds it, or locked, which a tap
// on it unlocks.
func (app *App) boostPill(c *ui.Context, w *Watching, y float32) {
	if !w.Boost {
		return
	}
	label := fmt.Sprintf("%g倍速播放中", float64(core.BoostRate))
	if w.BoostLocked {
		label = fmt.Sprintf("已锁定%g倍速", float64(core.BoostRate))
	}
	ui.Box(c).Absolute().Top(y).Left(0).Right(0).Center().PassThrough().Children(func() {
		b := ui.ButtonBase(c.Key("boost")).Height(30).PaddingX(12).Gap(6).Radius(999).AlignItems(ui.Center).
			Material(glass.Glass{Style: glass.Clear}).Label(label).Disabled(!w.BoostLocked)
		if w.BoostLocked {
			b.Description("轻点取消锁定")
		}
		b.Children(func() {
			sfIcon(c, ternary(w.BoostLocked, "lock.fill", "forward.fill")).Size(12).Color(white)
			ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(white).SingleLine()
			if w.BoostLocked {
				ui.Text(c, "· 取消").FontSize(13).TextColor(white.Alpha(0.6)).SingleLine()
			}
		})
		if b.Clicked() {
			w.LockBoost(false)
		}
	})
}

// railButton is a button of the rail: a symbol over its label.
func railButton(c *ui.Context, symbol, label string, color ui.Color) ui.Element {
	b := ui.ButtonBase(c).Width(56).Padding(4, 0).Center().Label(label)
	pressable(b, ui.Transparent, ui.Transparent, 0.9)
	b.Children(func() {
		ui.Column(c).Gap(3).AlignItems(ui.Center).Children(func() {
			sfIcon(c, symbol).Size(28).Color(color)
			ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(white).SingleLine()
		})
	})
	return b
}

// rail is the column of buttons on the right: following the drama, the
// episodes and the danmaku.
func (app *App) rail(c *ui.Context, w *Watching) {
	p := app.pal
	ref := w.Ref()
	following := app.Lib.Following(ref)
	ui.Column(c.Key("rail")).Gap(14).AlignSelf(ui.End).Margin(0, 8, 0, 0).PassThrough().TextShadow(0, 1, 4, ui.RGBA(0, 0, 0, 0.5)).Children(func() {
		follow := railButton(c.Key("follow"), ternary(following, "heart.fill", "heart"), ternary(following, "已追", "追剧"), ternary(following, p.accent, white)).
			Role(ui.RoleToggleButton).Checked(following)
		if follow.Clicked() {
			app.ToggleFollow(ref.Source, w.Show)
		}
		if w.Detail != nil && railButton(c.Key("eps"), "rectangle.stack.fill", "选集", white).Clicked() {
			touchOf(w).sheet = episodesSheet
		}
		if w.Has(source.CapDanmaku) {
			on := app.Lib.Danmaku
			dm := railButton(c.Key("dm"), ternary(on, "text.bubble.fill", "text.bubble"), ternary(on, "弹幕开", "弹幕关"), ternary(on, p.accent, white)).
				Role(ui.RoleToggleButton).Checked(on).Label("弹幕")
			if dm.Clicked() {
				w.ToggleDanmaku()
			}
		}
	})
}

// uprightInfo is the drama's title, the episode and its synopsis, which a
// tap opens whole.
func (app *App) uprightInfo(c *ui.Context, w *Watching) {
	u := uiOf(w)
	ui.Column(c).Gap(6).Padding(0, 16).PassThrough().TextShadow(0, 1, 4, ui.RGBA(0, 0, 0, 0.5)).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Baseline).PassThrough().Children(func() {
			ui.Text(c, w.Show.Title).FontSize(17).Bold().TextColor(white).SingleLine().Shrink(1).Role(ui.RoleHeading).Level(1)
			if w.Detail != nil {
				ui.Text(c, fmt.Sprintf("第%d集", w.Index+1)).FontSize(14).FontWeight(500).TextColor(white.Alpha(0.75)).NoWrap().Shrink(0)
			}
		})
		desc := w.Show.Subtitle
		if w.Detail != nil && w.Detail.Description != "" {
			desc = w.Detail.Description
		}
		if desc == "" {
			return
		}
		d := ui.ButtonBase(c.Key("desc")).AlignItems(ui.Start).Justify(ui.Start).Label("简介").Description(desc).Expanded(u.descOpen)
		d.Children(func() {
			t := ui.Text(c, desc).FontSize(13.5).LineHeight(1.45).TextColor(white.Alpha(0.85)).Grow(1).Shrink(1)
			t.MaxLines(ternary(u.descOpen, 8, 2))
		})
		if d.Clicked() {
			u.descOpen = !u.descOpen
		}
	})
}

// episodesBar is the bar along the bottom that opens the episodes, which
// says which plays of how many.
func (app *App) episodesBar(c *ui.Context, w *Watching, show float32) {
	if w.Detail == nil {
		return
	}
	n := len(w.Detail.Episodes)
	b := ui.ButtonBase(c.Key("eps-bar")).Height(46).Margin(4, 12, 6).PaddingX(14).Gap(8).Radius(12).AlignItems(ui.Center).
		Label("选集").Value(fmt.Sprintf("第%d集，全%d集", w.Index+1, n)).Opacity(show)
	pressable(b, white.Alpha(0.1), white.Alpha(0.16), 0.98)
	b.Children(func() {
		sfIcon(c, "rectangle.stack.fill").Size(15).Color(white)
		ui.Text(c, "选集").FontSize(14).FontWeight(600).TextColor(white)
		ui.Text(c, fmt.Sprintf("· 第%d集 / 全%d集", w.Index+1, n)).FontSize(14).TextColor(white.Alpha(0.7)).Grow(1).SingleLine()
		sfIcon(c, "chevron.right").Size(13).Color(white.Alpha(0.6))
	})
	if b.Clicked() {
		touchOf(w).sheet = episodesSheet
	}
}

// touchProgress is the seek bar of a touch screen: a thin line that a
// finger scrubs, which thickens as it does, inset by inset on each side.
func (app *App) touchProgress(c *ui.Context, w *Watching, inset float32) {
	pl := w.Player
	dur := 1.0
	if pl != nil {
		dur = max(pl.Duration().Seconds(), 1)
		if !w.Dragging {
			w.Seek = pl.Position().Seconds()
		}
	} else {
		w.Seek = 0
	}
	s := ui.SliderBase(c.Key("seek"), &w.Seek, 0, dur).Height(28).Margin(0, inset).Label("进度").Disabled(pl == nil).
		Value(spokenTime(w.Seek) + "，共" + spokenTime(dur))
	if s.Changed() && pl != nil {
		pl.Seek(core.Seconds(w.Seek))
	}
	if w.Dragging && !s.Dragging() {
		w.SyncNowPlaying()
	}
	w.Dragging = s.Dragging()
	hot := s.AnimateTo("hot", boolf(w.Dragging), ui.Smooth)
	at := float32(w.Seek / dur)
	accent := app.pal.accent
	s.Draw(func(pt *ui.Painter, r ui.Rect) {
		h := 2 + 4*hot
		y := r.Y + (r.H-h)/2
		pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, white.Alpha(0.25), h/2)
		pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W * at, H: h}, ternary(hot > 0.01, accent, white.Alpha(0.85)), h/2)
		k := 6 + 8*hot
		pt.Fill(ui.Rect{X: r.X + r.W*at - k/2, Y: r.Y + (r.H-k)/2, W: k, H: k}, white, k/2)
	})
}

// pictureGestures has the picture follow a finger: a tap plays or pauses
// it on a phone held upright, and shows or hides the controls on a stage,
// where a double tap on a side seeks; a hold plays it at the boost's rate,
// which sliding down locks; a swipe goes from episode to episode where
// swipes says so.
func (app *App) pictureGestures(c *ui.Context, w *Watching, pic ui.Element, swipes bool) {
	t := touchOf(w)
	g := &t.pic
	now := c.Now()
	clicked := pic.Clicked()
	down, x, y, dx, dy := fingerOn(pic, g)
	if t.swipeTo != 0 {
		down = false // the episodes are on their way
	}
	vy := float32(0)
	if _, v, ok := pic.DragEnded(); ok {
		vy = v
	}
	switch g.step(down, x, y, dx, dy, now, w.BoostLocked, swipes) {
	case gestureTap:
		app.pictureTap(w, swipes, now, g.x, g.y, pic.Bounds().W)
	case gestureHoldStart:
		w.HoldBoost(true)
	case gestureHoldEnd:
		w.HoldBoost(false)
	case gestureLock:
		w.LockBoost(true)
	case gestureUnlock:
		w.LockBoost(false)
	case gestureSwipeEnd:
		_, height := c.Size()
		app.endSwipe(w, g.dy, vy, height)
	default:
		// A click without a finger: a screen reader's, or Enter.
		if clicked && g.phase == gestureIdle && now.Sub(g.endAt) > doubleTap {
			app.pictureTap(w, swipes, now, -1, -1, 0)
		}
	}
	if held := g.holdingFor(now); held > 0 {
		c.After(holdDelay - held) // to notice the hold
	}
}

// pictureTap is a tap on the picture at x, y of a picture width wide: it
// plays or pauses the video on a phone held upright (upright), and on a
// stage shows or hides the controls, or seeks by a double tap on a side.
func (app *App) pictureTap(w *Watching, upright bool, now time.Time, x, y, width float32) {
	t := touchOf(w)
	if upright {
		w.TogglePlay()
		return
	}
	double := x >= 0 && t.pic.double(now, x, y)
	if double && width > 0 && (x < width/3 || x > width*2/3) {
		t.chromeOn = !t.chromeOn // the first tap's toggle undone
		t.seekBy = ternary(x < width/3, -10, 10)
		t.seekAt = now
		w.SeekBy(float64(t.seekBy))
		return
	}
	if double {
		t.chromeOn = !t.chromeOn
		w.TogglePlay()
		return
	}
	shown := stageChrome(t.chromeOn, w.Player != nil && w.Player.Playing(), now.Sub(t.chromeAt))
	t.chromeOn, t.chromeAt = !shown, now
}

func abs(v float32) float32 { return max(v, -v) }
