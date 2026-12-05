package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/giuem/ichiwa/internal/source"
)

// Phones held upright take the short-drama player, a folded or unfolded
// Duo included; tablets, phones on their side and players the user turned
// on its side take the stage, and computers the desktop's.
func TestPlayerLayoutFor(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height float32
		landscape     bool
		want          playerLayout
	}{
		{"iPhone", 393, 852, false, playerUpright},
		{"folded Duo", 466, 678, false, playerUpright},
		{"unfolded Duo", 669, 951, false, playerUpright},
		{"iPad's Slide Over", 320, 1100, false, playerUpright},
		{"iPhone turned by the user", 393, 852, true, playerStage},
		{"iPhone on its side", 852, 393, false, playerStage},
		{"folded Duo on its side", 678, 466, false, playerStage},
		{"iPad upright", 834, 1194, false, playerStage},
		{"iPad", 1194, 834, false, playerStage},
	} {
		if got := playerLayoutFor(formFor(true, tc.width), tc.width, tc.height, tc.landscape); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := playerLayoutFor(formFor(false, 393), 393, 852, false); got != playerDesktop {
		t.Errorf("a narrow window on a computer: %v", got)
	}
}

// A drama covers a phone when that crops little off its sides, and shows
// whole when it would crop more, or its top and bottom; the user's choice
// goes first.
func TestFillFor(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pref   string
		vw, vh int
		w, h   float32
		want   ui.Fit
	}{
		{"9:16 on an iPhone", "", 1080, 1920, 393, 852, ui.Cover},
		{"9:16 on an iPhone Pro Max", "", 720, 1280, 440, 956, ui.Cover},
		{"3:4 on an iPhone", "", 1080, 1440, 393, 852, ui.Contain},
		{"9:16 on a folded Duo", "", 1080, 1920, 466, 678, ui.Contain},
		{"9:16 on an unfolded Duo", "", 1080, 1920, 669, 951, ui.Contain},
		{"not loaded", "", 0, 0, 393, 852, ui.Contain},
		{"chosen whole", "contain", 1080, 1920, 393, 852, ui.Contain},
		{"chosen to fill", "cover", 1080, 1920, 466, 678, ui.Cover},
	} {
		if got := fillFor(tc.pref, tc.vw, tc.vh, tc.w, tc.h); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A slow swipe goes to the next or the last episode past a quarter of the
// screen; a throw goes its way from a little further than a tap; a throw
// back goes back.
func TestSwipeStep(t *testing.T) {
	const h = 852
	for _, tc := range []struct {
		name   string
		dy, vy float32
		want   int
	}{
		{"slow, a third up", -h / 3, -100, 1},
		{"slow, a fifth up", -h / 5, -100, 0},
		{"slow, a third down", h / 3, 100, -1},
		{"slow, a fifth down", h / 5, 0, 0},
		{"thrown up from near", -60, -900, 1},
		{"thrown up from a tap", -8, -900, 0},
		{"thrown down from near", 60, 900, -1},
		{"far up, thrown back", -h / 2, 900, 0},
	} {
		if got := swipeStep(tc.dy, tc.vy, h); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

// Past the end the episodes follow the finger less and less far, its way.
func TestRubberBand(t *testing.T) {
	const h = 852
	last := float32(0)
	for _, d := range []float32{20, 100, 300, 800} {
		got := rubberBand(d, h)
		if got <= last || got >= d {
			t.Errorf("rubberBand(%v) = %v after %v", d, got, last)
		}
		if back := rubberBand(-d, h); back != -got {
			t.Errorf("rubberBand(%v) = %v, want %v", -d, back, -got)
		}
		last = got
	}
}

// The stage's controls show once a tap brought them: while paused, and for
// a while as the video plays.
func TestStageChrome(t *testing.T) {
	for _, tc := range []struct {
		on, playing bool
		since       time.Duration
		want        bool
	}{
		{true, false, time.Hour, true},
		{true, true, chromeLinger - time.Millisecond, true},
		{true, true, chromeLinger, false},
		{false, false, 0, false},
		{false, true, 0, false},
	} {
		if got := stageChrome(tc.on, tc.playing, tc.since); got != tc.want {
			t.Errorf("stageChrome(%+v) = %v", tc, got)
		}
	}
}

// A phone's player holds a drama upright, lets a wide one turn the phone
// to fill the screen, and keeps the way the user turned it.
func TestOrientationFor(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		layout                      playerLayout
		landscape, upright, wideVid bool
		want                        mygo.Orientation
	}{
		{"an upright drama", playerUpright, false, false, false, mygo.OrientationPortrait},
		{"a wide drama", playerUpright, false, false, true, mygo.OrientationAny},
		{"turned on its side", playerStage, true, false, true, mygo.OrientationLandscape},
		{"turned back", playerUpright, false, true, true, mygo.OrientationPortrait},
		{"a tablet", playerStage, false, false, false, mygo.OrientationAny},
	} {
		if got := orientationFor(tc.layout, tc.landscape, tc.upright, tc.wideVid); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A finger taps, holds, locks the hold by sliding down and unlocks it by
// sliding up, swipes up or down where the picture swipes, and does nothing
// moving across.
func TestPictureGesture(t *testing.T) {
	now := time.Now()
	var g pictureGesture
	step := func(down bool, dx, dy float32, after time.Duration, locked, swipes bool) gestureEvent {
		return g.step(down, 100, 400, dx, dy, now.Add(after), locked, pictureMoves{swipes: swipes, back: true})
	}
	if step(true, 0, 0, 0, false, true) != gestureNothing || step(false, 0, 0, 100*time.Millisecond, false, true) != gestureTap {
		t.Fatal("a quick lift isn't a tap")
	}

	step(true, 0, 0, 0, false, true)
	if e := step(true, 2, 2, holdDelay, false, true); e != gestureHoldStart {
		t.Fatalf("held: %v", e)
	}
	if e := step(true, 0, lockSlide, holdDelay+time.Second, false, true); e != gestureLock {
		t.Fatalf("slid down while holding: %v", e)
	}
	if e := step(false, 0, 0, 2*time.Second, true, true); e != gestureHoldEnd {
		t.Fatalf("lifted after holding: %v", e)
	}

	step(true, 0, 0, 0, true, true)
	step(true, 0, 0, holdDelay, true, true)
	if e := step(true, 0, lockSlide, holdDelay+time.Second, true, true); e != gestureUnlock {
		t.Fatalf("slid down holding a locked boost: %v", e)
	}
	step(false, 0, 0, 2*time.Second, false, true)

	step(true, 0, 0, 0, false, true)
	step(true, 0, -40, 50*time.Millisecond, false, true)
	if g.phase != gestureSwipe || step(false, 0, 0, 100*time.Millisecond, false, true) != gestureSwipeEnd {
		t.Fatalf("a swipe up: %v", g.phase)
	}

	step(true, 0, 0, 0, false, false)
	step(true, 0, -40, 50*time.Millisecond, false, false)
	if g.phase != gestureAside || step(false, 0, 0, 100*time.Millisecond, false, false) != gestureNothing {
		t.Fatalf("a swipe where the picture doesn't swipe: %v", g.phase)
	}
	step(true, 0, 0, 0, false, true)
	step(true, 40, 5, 50*time.Millisecond, false, true)
	if g.phase != gestureAside {
		t.Fatalf("a move across: %v", g.phase)
	}
	if e := step(true, 0, 0, time.Second, false, true); e != gestureNothing {
		t.Fatalf("a finger that moved held: %v", e)
	}
	step(false, 0, 0, 2*time.Second, false, true)

	// From the left edge to the right, the page goes back; from further
	// in, or where the picture doesn't go back, it does nothing.
	for _, c := range []struct {
		x     float32
		moves pictureMoves
		want  gesturePhase
	}{
		{8, pictureMoves{swipes: true, back: true}, gestureBack},
		{100, pictureMoves{swipes: true, back: true}, gestureAside},
		{8, pictureMoves{swipes: true}, gestureAside},
	} {
		g.step(true, c.x, 400, 0, 0, now, false, c.moves)
		g.step(true, c.x, 400, 40, 5, now.Add(50*time.Millisecond), false, c.moves)
		if g.phase != c.want {
			t.Errorf("from %v, %+v: %v", c.x, c.moves, g.phase)
		}
		e := g.step(false, 0, 0, 0, 0, now.Add(100*time.Millisecond), false, c.moves)
		if (c.want == gestureBack) != (e == gestureBackEnd) {
			t.Errorf("from %v, %+v, lifted: %v", c.x, c.moves, e)
		}
	}
}

// A finger from the left edge closes the page let go past half the way,
// or thrown right; not thrown back.
func TestBackCommits(t *testing.T) {
	for _, c := range []struct {
		dx, vx float32
		want   bool
	}{
		{100, 0, false},
		{200, 0, true},
		{60, 800, true},
		{10, 800, false},
		{300, -800, false},
	} {
		if got := backCommits(c.dx, c.vx, 393); got != c.want {
			t.Errorf("%v at %v: %v", c.dx, c.vx, got)
		}
	}
}

// Two taps close together make a double tap; a third starts over.
func TestDoubleTap(t *testing.T) {
	now := time.Now()
	var g pictureGesture
	if g.double(now, 100, 100) {
		t.Fatal("one tap is a double")
	}
	if !g.double(now.Add(200*time.Millisecond), 110, 105) {
		t.Fatal("two taps aren't a double")
	}
	if g.double(now.Add(300*time.Millisecond), 110, 105) {
		t.Fatal("a third tap is a double")
	}
	if g.double(now.Add(2*time.Second), 300, 105) || g.double(now.Add(2100*time.Millisecond), 100, 105) {
		t.Fatal("taps far apart are a double")
	}
}

// gifPlayer is a player of a little GIF, which plays as the app's do.
func gifPlayer(t *testing.T, w, h int) videoPlayer {
	t.Helper()
	pal := color.Palette{color.Black, color.White}
	frames := &gif.GIF{}
	for range 2 {
		frames.Image = append(frames.Image, image.NewPaletted(image.Rect(0, 0, w, h), pal))
		frames.Delay = append(frames.Delay, 10)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, frames); err != nil {
		t.Fatal(err)
	}
	d, err := ui.NewGIFDecoder(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	p, err := ui.NewVideoPlayer(d)
	if err != nil {
		t.Fatal(err)
	}
	p.SetLoop(true)
	return videoPlayer{p}
}

// uprightTester is a phone held upright on the third of five episodes,
// playing.
func uprightTester(t *testing.T) (*App, *Watching, *ui.Tester) {
	app := viewApp(t, darkPalette())
	app.form = formTabs
	w := &Watching{App: app.App, Index: 2, Show: Card{Kind: source.CardMedia, ID: "d", Title: "某剧"},
		Detail: &Media{Episodes: []source.Episode{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"}}}}
	w.Player = gifPlayer(t, 9, 16)
	app.Watch = w
	tt := ui.NewTester(func(c *ui.Context) {
		app.form = formFor(true, 393)
		app.touchWatch(c, w)
	}, 393, 852)
	tt.SetInsets(59, 0, 34, 0)
	tt.Frame()
	return app, w, tt
}

// A tap on the picture of a phone held upright pauses it, and another
// plays it on.
func TestUprightTapPauses(t *testing.T) {
	_, w, tt := uprightTester(t)
	tt.FingerDown(200, 400)
	tt.Frame()
	tt.FingerUp(200, 400)
	tt.Frame()
	if !w.Paused {
		t.Fatal("a tap didn't pause")
	}
	// On the glyph that says it is paused, in the middle.
	tt.Advance(time.Second)
	tt.FingerDown(393/2, 852/2)
	tt.Frame()
	tt.FingerUp(393/2, 852/2)
	tt.Frame()
	if w.Paused {
		t.Fatal("a second tap didn't play")
	}
}

// swipe moves a finger from y0 to y1 at x, in steps of a frame each, and
// lifts it.
func swipe(tt *ui.Tester, x, y0, y1 float32) {
	tt.FingerDown(x, y0)
	tt.Frame()
	for i := 1; i <= 8; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(x, y0+(y1-y0)*float32(i)/8)
		tt.Frame()
	}
	tt.FingerUp(x, y1)
	tt.Frame()
	tt.Advance(time.Second)
}

// A swipe up goes to the next episode once the episodes settle, and one
// down to the episode before; a short one goes back.
func TestUprightSwipe(t *testing.T) {
	_, w, tt := uprightTester(t)
	swipe(tt, 200, 600, 250)
	if w.Index != 3 {
		t.Fatalf("after a swipe up: episode %d", w.Index+1)
	}
	swipe(tt, 200, 250, 600)
	if w.Index != 2 {
		t.Fatalf("after a swipe down: episode %d", w.Index+1)
	}
	tt.FingerDown(200, 400)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.FingerMove(200, 380)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.FingerMove(200, 370)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.FingerUp(200, 370)
	tt.Frame()
	tt.Advance(time.Second)
	if w.Index != 2 {
		t.Fatalf("after a short swipe: episode %d", w.Index+1)
	}
}

// At the first episode a swipe down goes back, and says why.
func TestUprightSwipeAtTheStart(t *testing.T) {
	app, w, tt := uprightTester(t)
	w.Index = 0
	tt.Frame()
	swipe(tt, 200, 250, 600)
	if w.Index != 0 || app.Toast != "已经是第一集" {
		t.Fatalf("episode %d, toast %q", w.Index+1, app.Toast)
	}
}

// A hold on the picture plays it at the boost's rate, which sliding down
// locks, and which then stays as the finger lifts.
func TestUprightHoldLocks(t *testing.T) {
	_, w, tt := uprightTester(t)
	tt.FingerDown(200, 400)
	tt.Frame()
	tt.Advance(holdDelay + 50*time.Millisecond)
	if !w.Boost {
		t.Fatal("a hold didn't boost")
	}
	if !tt.HasText("2倍速播放中") {
		t.Fatal("no pill says so")
	}
	tt.FingerMove(200, 400+lockSlide+5)
	tt.Frame()
	tt.FingerUp(200, 400+lockSlide+5)
	tt.Frame()
	if !w.Boost || !w.BoostLocked || w.Paused {
		t.Fatalf("slid down and lifted: boost %v, locked %v, paused %v", w.Boost, w.BoostLocked, w.Paused)
	}
	if err := tt.Click("已锁定2倍速"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.Boost || w.BoostLocked {
		t.Fatal("a tap on the pill didn't unlock")
	}
}

// The rail opens the episodes, and an episode chosen plays and closes them.
func TestEpisodeSheetPlays(t *testing.T) {
	_, w, tt := uprightTester(t)
	if err := tt.Click("选集"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	if touchOf(w).sheet != episodesSheet {
		t.Fatal("the episodes didn't open")
	}
	if err := tt.Click("第5集"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	if w.Index != 4 || touchOf(w).sheet != noSheet {
		t.Fatalf("chose the fifth: episode %d, sheet %v", w.Index+1, touchOf(w).sheet)
	}
}

// A tablet's stage shows its controls as the page opens, hides them a while
// into the video, and a tap brings them back.
func TestStageTapShowsControls(t *testing.T) {
	app := viewApp(t, darkPalette())
	w := &Watching{App: app.App, Index: 0, Show: Card{Kind: source.CardMedia, ID: "d", Title: "某剧"},
		Detail: &Media{Episodes: []source.Episode{{ID: "a"}, {ID: "b"}}}}
	w.Player = gifPlayer(t, 16, 9)
	app.Watch = w
	tt := ui.NewTester(func(c *ui.Context) {
		app.form = formFor(true, 1194)
		app.touchWatch(c, w)
	}, 1194, 834)
	tt.Frame()
	controls := func() bool { _, ok := tt.AccessByRole(ui.RoleButton, "上一集"); return ok }
	if !controls() {
		t.Fatal("no controls as the page opens")
	}
	tt.Advance(chromeLinger + time.Second)
	if controls() {
		t.Fatal("the controls stayed over the video")
	}
	tt.FingerDown(300, 400)
	tt.Frame()
	tt.FingerUp(300, 400)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if !controls() || w.Paused {
		t.Fatalf("a tap: controls %v, paused %v", controls(), w.Paused)
	}
}

// The touch player's symbols draw on iOS, which has only their fallbacks.
func TestTouchSymbolsHaveFallbacks(t *testing.T) {
	names := regexp.MustCompile(`"[a-z]+(\.[a-z0-9]+)+"`)
	for _, file := range []string{"watch_upright.go", "watch_stage.go", "watch_sheets.go"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range names.FindAll(src, -1) {
			if name := string(q[1 : len(q)-1]); symbolFallbacks[name] == nil {
				t.Errorf("%s: no fallback for %q", file, name)
			}
		}
	}
}

// ⋯ holds the player's settings: a switch turns playing in the background
// off and on.
func TestMoreSheetBackground(t *testing.T) {
	app, w, tt := uprightTester(t)
	app.Lib.Background = true
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	if touchOf(w).sheet != moreSheet {
		t.Fatal("⋯ didn't open its sheet")
	}
	sw := accessOf(t, tt, ui.RoleSwitch, "后台播放").Bounds
	tt.FingerDown(sw.X+sw.W/2, sw.Y+sw.H/2)
	tt.Frame()
	tt.FingerUp(sw.X+sw.W/2, sw.Y+sw.H/2)
	tt.Frame()
	if app.Lib.Background {
		t.Fatal("the switch didn't turn playing in the background off")
	}
}

// A wide drama shows in a band a little above the middle, above the
// controls, as far as the top bar lets it; an upright one takes the whole
// screen. Contained, the picture keeps its shape.
func TestPictureBox(t *testing.T) {
	const barEnd = 111
	b := pictureBox(1920, 1080, 393, 852, barEnd, 700)
	if mid := b.Y + b.H/2; mid < 852*0.42-1 || mid > 852*0.42+1 {
		t.Errorf("with room: %+v", b)
	}
	b = pictureBox(1920, 1080, 393, 852, barEnd, 460)
	if b.Y < barEnd || b.Y+b.H > 460 {
		t.Errorf("on an iPhone, controls from 460: %+v", b)
	}
	b = pictureBox(1920, 1080, 466, 678, 52, 310)
	if b.Y != 52 || b.W != 466 {
		t.Errorf("on a folded Duo: %+v", b)
	}
	if b := pictureBox(1080, 1920, 393, 852, barEnd, 480); b != (ui.Rect{W: 393, H: 852}) {
		t.Errorf("an upright drama: %+v", b)
	}
	got := shownRect(ui.Rect{W: 466, H: 678}, 1080, 1920, ui.Contain)
	if got.H != 678 || got.W < 381 || got.W > 382 || got.X < 42 || got.X > 43 {
		t.Errorf("contained: %+v", got)
	}
	if got := shownRect(ui.Rect{W: 393, H: 852}, 1080, 1920, ui.Cover); got != (ui.Rect{W: 393, H: 852}) {
		t.Errorf("covered: %+v", got)
	}
}

// across moves a finger from x0 to x1 at y, in eight steps of every
// apart, and lifts it.
func across(tt *ui.Tester, y, x0, x1 float32, every time.Duration) {
	tt.FingerDown(x0, y)
	tt.Frame()
	for i := 1; i <= 8; i++ {
		tt.Advance(every)
		tt.FingerMove(x0+(x1-x0)*float32(i)/8, y)
		tt.Frame()
	}
	tt.FingerUp(x1, y)
	tt.Frame()
	for range 30 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
}

// A finger from the left edge thrown right closes the player, one let go
// slowly short of half the way leaves it; from further in it does nothing.
func TestUprightEdgeSwipeCloses(t *testing.T) {
	app, w, tt := uprightTester(t)
	across(tt, 400, 6, 120, 100*time.Millisecond)
	if app.Watch == nil || touchOf(w).leaving {
		t.Fatal("a slow, short swipe from the edge closed the player")
	}
	across(tt, 400, 100, 380, 16*time.Millisecond)
	if app.Watch == nil {
		t.Fatal("a swipe from the middle closed the player")
	}
	across(tt, 400, 6, 120, 16*time.Millisecond)
	if app.Watch != nil {
		t.Fatal("a swipe from the edge didn't close the player")
	}
}

// The heart left of ⋯ follows the drama; the episodes and the danmaku
// have no rail.
func TestUprightTopBar(t *testing.T) {
	app, w, tt := uprightTester(t)
	if err := tt.Click("追剧"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !app.Lib.Following(w.Ref()) {
		t.Fatal("the heart didn't follow the drama")
	}
	heart, _ := tt.AccessByRole(ui.RoleToggleButton, "追剧")
	more, _ := tt.AccessByRole(ui.RoleButton, "更多")
	if heart.Bounds.X >= more.Bounds.X || heart.Bounds.Y != more.Bounds.Y {
		t.Fatalf("the heart at %+v, ⋯ at %+v", heart.Bounds, more.Bounds)
	}
	if _, ok := tt.AccessByRole(ui.RoleToggleButton, "弹幕"); ok {
		t.Fatal("the danmaku has a button over the picture")
	}
}

// A wide drama's full screen sits beside the episodes and turns the player
// on its side, whose swipes go from episode to episode.
func TestWideFullScreenSwipes(t *testing.T) {
	app, w, tt := uprightTester(t)
	w.Player = gifPlayer(t, 16, 9)
	tt.Frame()
	eps, _ := tt.AccessByRole(ui.RoleButton, "选集")
	full, ok := tt.AccessByRole(ui.RoleButton, "全屏")
	if !ok || full.Bounds.Y != eps.Bounds.Y || full.Bounds.X <= eps.Bounds.X {
		t.Fatalf("full screen at %+v, the episodes at %+v", full.Bounds, eps.Bounds)
	}
	if err := tt.Click("全屏"); err != nil {
		t.Fatal(err)
	}
	if !touchOf(w).landscape {
		t.Fatal("full screen didn't turn the player")
	}
	side := ui.NewTester(func(c *ui.Context) {
		app.form = formFor(true, 852)
		app.touchWatch(c, w)
	}, 852, 393)
	side.Frame()
	swipe(side, 400, 240, 20)
	if w.Index != 3 {
		t.Fatalf("after a swipe up on its side: episode %d", w.Index+1)
	}
}
