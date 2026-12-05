package ui

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/source"
)

// playerLayout is how the player page lays out on a device and a window.
type playerLayout uint8

const (
	// playerDesktop is a computer's: the controls come with the pointer.
	playerDesktop playerLayout = iota
	// playerUpright is a phone's held upright: the video fills the screen,
	// its controls stay over it, and a finger swipes from one episode to
	// the next, as short-drama apps do.
	playerUpright
	// playerStage is a tablet's, or a phone's on its side: the video on a
	// stage whose controls a tap brings, beside the panel where it fits.
	playerStage
)

// playerLayoutFor is the layout of a window width×height on a device of
// form f; landscape tells the user turned the player on its side.
func playerLayoutFor(f form, width, height float32, landscape bool) playerLayout {
	switch {
	case f == formDesktop:
		return playerDesktop
	case f == formTabs && height > width && !landscape:
		return playerUpright
	}
	return playerStage
}

// shortStage is the height under which a touch stage is a phone's on its
// side, which the video fills alone: the smallest iPad is taller.
const shortStage = 600

// coverCrop is the most of its width a video gives up on each side to
// fill a phone held upright.
const coverCrop = 0.1

// fillFor is how a video vw×vh fills a screen w×h, as pref (Library.Fill)
// says or, without one, by its shape: it covers the screen when that crops
// at most coverCrop off its left and right, as a 9:16 drama on a 19.5:9
// phone, and shows whole otherwise. It never crops the top and bottom,
// where dramas burn in their subtitles and titles.
func fillFor(pref string, vw, vh int, w, h float32) ui.Fit {
	switch pref {
	case "contain":
		return ui.Contain
	case "cover":
		return ui.Cover
	}
	if vw <= 0 || vh <= 0 || w <= 0 || h <= 0 {
		return ui.Contain
	}
	video, screen := float32(vw)/float32(vh), w/h
	if video < screen { // covering would crop the top and bottom
		return ui.Contain
	}
	if (1-screen/video)/2 <= coverCrop {
		return ui.Cover
	}
	return ui.Contain
}

// wideVideo tells a video vw×vh is wider than tall: a phone held upright
// shows it in a band, and turns on its side to fill the screen with it.
func wideVideo(vw, vh int) bool { return vw > vh && vh > 0 }

// The swipe from one episode to the next: how far, as a share of the
// screen's height, a finger lifted takes it, and how fast and far it is
// thrown to take it anyway.
const (
	swipeCommit = 0.25
	flingSpeed  = 500 // DIPs a second
	flingMin    = 24  // DIPs
)

// swipeStep is where a finger lifted dy down from where it landed, at vy
// DIPs a second, takes the episodes on a screen height high: 1 the next,
// up the screen, -1 the one before, 0 back where it was. A throw goes its
// way; a slow lift goes by how far it went.
func swipeStep(dy, vy, height float32) int {
	switch {
	case vy <= -flingSpeed:
		return ternary(dy < -flingMin, 1, 0)
	case vy >= flingSpeed:
		return ternary(dy > flingMin, -1, 0)
	case dy <= -height*swipeCommit:
		return 1
	case dy >= height*swipeCommit:
		return -1
	}
	return 0
}

// rubberBand is how far a finger d past the end of what follows it moves
// it on a screen size long: less and less far, as iOS's scroll views go.
func rubberBand(d, size float32) float32 {
	if size <= 0 {
		return 0
	}
	const c = 0.55
	a := max(d, -d)
	moved := (1 - 1/(a*c/size+1)) * size
	return ternary(d < 0, -moved, moved)
}

// backCommits tells whether a finger lifted dx right of where it landed
// on the left edge, at vx DIPs a second, closes a page width wide: thrown
// right, or let go past half the way.
func backCommits(dx, vx, width float32) bool {
	switch {
	case vx >= flingSpeed:
		return dx > flingMin
	case vx <= -flingSpeed:
		return false
	}
	return dx >= width/2
}

// backOffset is how far right the player el shows, its shadow over what
// it uncovers: following a finger from the left edge, then sliding off a
// screen width wide, closing the page as it goes, or back.
func (app *App) backOffset(c *ui.Context, w *Watching, el ui.Element, width float32) float32 {
	t := touchOf(w)
	x := float32(0)
	if t.pic.phase == gestureBack {
		x = el.Jump("back", max(t.pic.dx, 0))
	} else {
		to := boolf(t.leaving) * width
		x = el.AnimateTo("back", to, settle)
		if t.leaving && abs(x-to) < 0.5 {
			app.CloseWatch()
		}
	}
	if x > 0 {
		ui.Box(c.Key("uncovered")).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(-1).Background(app.pal.surface)
		el.Shadow(-6, 0, 24, 0, ui.RGBA(0, 0, 0, 0.5))
	}
	return x
}

// stageChrome tells whether a touch stage's controls show: once a tap
// brought them (on), while the video is paused, and for chromeLinger since
// they last were asked for while it plays.
func stageChrome(on, playing bool, since time.Duration) bool {
	return on && (!playing || since < chromeLinger)
}

// orientationFor is how a phone's screen may turn on the player: on its
// side once the user turned the player so (landscape), upright once they
// turned it back (upright) and for a video held upright, and as the phone
// is held otherwise, which turns a wide video's band into a full screen.
func orientationFor(layout playerLayout, landscape, upright, wide bool) mygo.Orientation {
	switch {
	case landscape:
		return mygo.OrientationLandscape
	case upright, layout == playerUpright && !wide:
		return mygo.OrientationPortrait
	}
	return mygo.OrientationAny
}

// systemLook is what the player asks of a phone's bars and its screen.
type systemLook struct {
	style       mygo.BarStyle
	hidden      bool
	orientation mygo.Orientation
}

// outsideLook is the look of the pages outside the player.
var outsideLook = systemLook{style: mygo.BarStyleAuto, orientation: mygo.OrientationAny}

// shownLook is what the system was last asked for.
var shownLook = outsideLook

// showLook asks the system for l, only what changed.
func showLook(l systemLook) {
	if l.style != shownLook.style {
		mygo.SystemBars.SetStyle(l.style)
	}
	if l.hidden != shownLook.hidden {
		mygo.SystemBars.SetHidden(l.hidden)
	}
	if l.orientation != shownLook.orientation {
		mygo.SetOrientations(l.orientation)
	}
	shownLook = l
}

// touchSheet is the sheet that shows over a phone's player: one at a
// time, as one opens from another.
type touchSheet uint8

const (
	noSheet touchSheet = iota
	episodesSheet
	speedSheet
	moreSheet
	danmakuSheet
	sheetCount
)

// touchState is what the player keeps of a touch screen.
type touchState struct {
	pic pictureGesture

	// swipeTo is the step (swipeStep) the episodes settle on once the
	// finger lifted, 0 for where they were.
	swipeTo int
	// leaving tells a finger from the left edge let go far enough to
	// close the page, which slides off to the right first.
	leaving bool

	// chromeOn tells a tap brought the stage's controls, at chromeAt.
	chromeOn bool
	chromeAt time.Time
	// seekAt is when a double tap last sought, seekBy how far.
	seekAt time.Time
	seekBy int

	// full tells a tablet's stage hides the panel and the status bar;
	// landscape that the user turned a phone's player on its side, and
	// upright that they turned it back, which holds until they turn it
	// again.
	full, landscape, upright bool

	// sheet is the sheet asked for; open is what each sheet is told, which
	// it keeps the place of to animate.
	sheet touchSheet
	open  [sheetCount]bool
	// tall opens the episodes at their taller detent.
	tall bool
	// peek holds the episodes this far up or down, as the tour shows a
	// swipe midway.
	peek float32
}

// touchOf is the touch state of the player page w.
func touchOf(w *Watching) *touchState { return &uiOf(w).touch }

// playerLook is what the player page asks of a phone's bars and screen.
func (app *App) playerLook(w *Watching, layout playerLayout, full bool) systemLook {
	t := touchOf(w)
	wide := false
	if p := w.Player; p != nil && p.Ready() {
		wide = wideVideo(p.Size())
	}
	return systemLook{
		style:       mygo.BarStyleLight,
		hidden:      layout == playerStage && full,
		orientation: orientationFor(layout, t.landscape, t.upright, wide),
	}
}

// touchWatch is the player page on a touch screen.
func (app *App) touchWatch(c *ui.Context, w *Watching) {
	t := touchOf(w)
	if t.chromeAt.IsZero() { // the stage's controls show as the page opens
		t.chromeOn, t.chromeAt = true, c.Now()
	}
	width, height := c.Size()
	layout := playerLayoutFor(app.form, width, height, t.landscape)
	full := t.full || t.landscape || height < shortStage
	if app.win != nil { // tests have no system to ask
		showLook(app.playerLook(w, layout, full))
	}
	// Leaving the page gives the other pages their look back.
	ui.Box(c.Key("player-look")).Absolute().Size(0, 0).AccessHidden(true).OnUnmount(func() {
		if app.win != nil {
			showLook(outsideLook)
		}
	})
	c.Root().Background(black).KeepFocus()
	app.playerKeys(c, w)
	c.OnShortcut(0, ui.KeyF, func() { app.toggleTouchFull(w, height, time.Now()) })
	c.OnShortcut(0, ui.KeyE, func() { app.toggleTouchEpisodes(w, layout, width, full) })
	back := func() { app.touchBack(w, height, time.Now()) }
	c.OnShortcut(0, ui.KeyEscape, back)
	c.OnShortcut(0, ui.KeyBack, back)
	playing := app.playerTick(c, w)
	if layout == playerUpright {
		app.uprightPlayer(c, w, playing)
		return
	}
	if !core.DrawerFits(width, full) || w.Detail == nil {
		w.Drawer = false
	}
	// Edge to edge: the stage keeps its controls inside the safe area.
	player := ui.Row(c.Key("stage-row")).Absolute().Top(0).Left(0).Right(0).Bottom(0).AlignItems(ui.Stretch)
	player.Translate(app.backOffset(c, w, player, width), 0).Children(func() {
		app.touchStage(c, w, playing, full)
		if w.Panel && !full && app.panelRoom(c) {
			app.sidePanel(c, w)
		}
	})
	app.touchSheets(c, w)
}

// toggleTouchFull turns a phone's player on its side or back upright, or
// has a tablet's fill the screen or not.
func (app *App) toggleTouchFull(w *Watching, height float32, now time.Time) {
	t := touchOf(w)
	switch {
	case t.landscape || height < shortStage:
		t.turn(false, now)
	case app.form == formTabs:
		t.turn(true, now)
	default:
		t.full = !t.full
	}
}

// turn turns a phone's player on its side, or back upright, where it stays
// as the phone turns until the user turns it again. The controls show as
// it turns.
func (t *touchState) turn(landscape bool, now time.Time) {
	t.landscape, t.upright = landscape, !landscape
	t.chromeOn, t.chromeAt = true, now
}

// toggleTouchEpisodes opens or closes the episodes, wherever they go.
func (app *App) toggleTouchEpisodes(w *Watching, layout playerLayout, width float32, full bool) {
	if layout == playerUpright {
		t := touchOf(w)
		t.sheet = ternary(t.sheet == episodesSheet, noSheet, episodesSheet)
		return
	}
	w.ToggleEpisodes(width, full)
}

// touchBack goes back a step: what shows over the video closes, then the
// player leaves full screen, then the page closes.
func (app *App) touchBack(w *Watching, height float32, now time.Time) {
	t := touchOf(w)
	switch {
	case t.sheet != noSheet:
		t.sheet = noSheet
	case w.Drawer:
		w.Drawer = false
	case t.landscape || height < shortStage:
		app.toggleTouchFull(w, height, now)
	case t.full:
		t.full = false
	default:
		app.CloseWatch()
	}
}

// playerKeys are the keys of the player page that do the same on every
// device: a tablet's keyboard drives the player as a computer's does.
func (app *App) playerKeys(c *ui.Context, w *Watching) {
	c.OnShortcut(0, ui.KeySpace, w.TogglePlay)
	c.OnShortcut(0, ui.KeyLeft, func() { w.SeekBy(-5) })
	c.OnShortcut(0, ui.KeyRight, func() {
		if w.RightAt.IsZero() {
			w.RightAt = time.Now()
		}
	})
	w.HoldRight(c.KeyDown(ui.KeyRight), time.Now())
	if !w.RightAt.IsZero() && !w.Boost {
		c.After(50 * time.Millisecond) // to notice the hold
	}
	c.OnShortcut(0, ui.KeyUp, func() { w.Step(-1) })
	c.OnShortcut(0, ui.KeyDown, func() { w.Step(1) })
	c.OnShortcut(0, ui.KeyA, w.ToggleAutoplay)
	if w.Has(source.CapDanmaku) {
		c.OnShortcut(0, ui.KeyD, w.ToggleDanmaku)
	}
	c.OnShortcut(0, ui.KeyM, w.ToggleMute)
	c.OnShortcut(0, ui.KeyMinus, func() { w.NudgeVolume(-0.1) })
	c.OnShortcut(0, ui.KeyEqual, func() { w.NudgeVolume(0.1) })
	c.OnShortcut(0, ui.KeyBracketLeft, func() { w.StepSpeed(-1) })
	c.OnShortcut(0, ui.KeyBracketRight, func() { w.StepSpeed(1) })
}

// playerTick is what the player page does each frame on every device: it
// tells screen readers what started, keeps the clock going while the
// video plays, saves how far it got and fetches its comments. It tells
// whether the video plays.
func (app *App) playerTick(c *ui.Context, w *Watching) bool {
	if news := w.News(); news != "" && news != uiOf(w).told {
		uiOf(w).told = news
		c.Announce(news)
	}
	playing := w.Player != nil && w.Player.Playing()
	if w.Player != nil {
		if playing {
			c.After(250 * time.Millisecond) // the clock and the progress bar
		}
		if !w.Dragging {
			w.SaveProgress()
		}
	}
	w.SyncDanmaku()
	return playing
}
