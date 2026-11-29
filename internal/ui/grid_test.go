package ui

import (
	"context"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/giuem/ichiwa/internal/source"
	"github.com/giuem/ichiwa/internal/source/sourcetest"
)

// manyCards is n cards, every seventh without a line under its title.
func manyCards(from, n int) []Card {
	cards := make([]Card, n)
	for i := range cards {
		k := from + i
		cards[i] = Card{Kind: source.CardMedia, ID: fmt.Sprint("m", k), Title: fmt.Sprint("短剧", k), Badges: []string{"全80集"}}
		if k%7 != 0 {
			cards[i].Note = "共80集"
		}
	}
	return cards
}

// builtCards counts the cards the last frame built.
func builtCards(tt *ui.Tester) int {
	n := 0
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton {
			n++
		}
	}
	return n
}

func gridView(app *App, sc *ui.ScrollState, cards []Card) func(c *ui.Context) {
	return func(c *ui.Context) {
		ui.Scroll(c).TrackScroll(sc).Grow(1).Children(func() { app.grid(c, gridIn{sc: sc}, cards, episodesExtras) })
	}
}

// A long grid builds the cards near the view only, and those it builds as
// it scrolls are where they would be were all of them built.
func TestGridBuildsWhatShows(t *testing.T) {
	app := viewApp(t, lightPalette())
	cards := manyCards(0, 600)
	var sc ui.ScrollState
	tt := ui.NewTester(gridView(app, &sc, cards), 1100, 700)
	tt.Frame()
	if n := builtCards(tt); n == 0 || n > 60 {
		t.Fatalf("%d cards built of 600", n)
	}
	if !tt.HasText("短剧0") || tt.HasText("短剧599") {
		t.Fatal("the grid built the wrong cards at the top")
	}
	cols, _ := columns(1100 - sidebarWidth - 2*pagePad - 12)
	first, _ := tt.Find("短剧0")
	second, _ := tt.Find(fmt.Sprint("短剧", cols))
	pitch, maxY := second.Y-first.Y, sc.MaxY
	// Down the grid and back, each card is where its row puts it.
	for _, k := range []int{300, 41, 597, 0, 160} {
		sc.Y = float32(k/cols) * pitch
		tt.Frame()
		name := fmt.Sprint("短剧", k-k%cols)
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("%s isn't built scrolled to it", name)
		}
		if abs32(r.Y+sc.Y-first.Y-float32(k/cols)*pitch) > 0.5 {
			t.Errorf("%s is at %v scrolled to %v, row %d at %v apart", name, r.Y, sc.Y, k/cols, pitch)
		}
		if n := builtCards(tt); n > 60 {
			t.Errorf("%d cards built scrolled to %s", n, name)
		}
		if sc.MaxY != maxY {
			t.Errorf("the grid is %v tall scrolled to %s, %v at the top", sc.MaxY, name, maxY)
		}
	}
}

// recordsExtras draws cards as the records of the follows page do: a block
// of 20 rows of those watched, with how much was, after 20 of those not,
// more than a grid builds at once.
func recordsExtras(c *ui.Context, app *App, cols int) func(i int, s Card) cardExtras {
	return func(i int, s Card) cardExtras {
		r := &Record{Source: "a", Card: s, Episode: 2, Episodes: 80}
		if i/(20*cols)%2 == 0 {
			return cardExtras{badge: watchBadge(r), shape: shapeWatched, source: "a", under: func() string {
				app.watchBar(c, r)
				return app.recordLine(c, "a", "1小时前")
			}}
		}
		return cardExtras{shape: shapeRecord, source: "a", under: func() string { return app.recordLine(c, "a", "还没看") }}
	}
}

// oddExtras draws a block of 20 rows of cards drawing under their titles
// something taller than a grid guesses before it measures one, after 20
// rows of cards watched.
func oddExtras(c *ui.Context, app *App, cols int) func(i int, s Card) cardExtras {
	watched := recordsExtras(c, app, cols)
	return func(i int, s Card) cardExtras {
		if i/(20*cols)%2 == 1 {
			return watched(0, s) // the first block's are
		}
		return cardExtras{source: "a", under: func() string {
			ui.Box(c).Height(37)
			return ""
		}}
	}
}

// shownCards are the cards wholly in the window, by name.
func shownCards(tt *ui.Tester, h float32) map[string]ui.Rect {
	shown := map[string]ui.Rect{}
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Bounds.Y > 0 && a.Bounds.Y+a.Bounds.H < h {
			shown[a.Name] = a.Bounds
		}
	}
	return shown
}

// A grid first shown down among cards of one height measures a card of
// each of the others too, so that scrolled up into those, what shows moves
// as far as it scrolled.
func TestGridScrollsUpSteady(t *testing.T) {
	app := viewApp(t, lightPalette())
	cards := manyCards(0, 600)
	cols, w := columns(1100 - sidebarWidth - 2*pagePad - 12)
	// Down in the second block, of the cards watched.
	sc := ui.ScrollState{Y: 32 * (w/cover + shapeRests[shapeWatched] + rowGap)}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).TrackScroll(&sc).Grow(1).Children(func() {
			app.grid(c, gridIn{sc: &sc}, cards, oddExtras(c, app, cols))
		})
	}, 1100, 900)
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("the grid keeps asking for frames")
	}
	for _, shape := range []cardShape{shapeWatched, shapeUnder} {
		if _, ok := app.cardGrid.rest[shape]; !ok {
			t.Fatalf("no card %s measured", shape)
		}
	}
	tt.Frame()
	before := shownCards(tt, 900)
	if len(before) == 0 {
		t.Fatal("nothing shows")
	}
	// Into the block above, of the cards watched, in steps short enough
	// for a row to show whole on both sides of each.
	for step := range 320 {
		sc.Y -= 25
		tt.Frame()
		after := shownCards(tt, 900)
		moved := false
		for name, r := range before {
			if a, ok := after[name]; ok {
				moved = true
				if abs32(a.Y-r.Y-25) > 1 {
					t.Fatalf("step %d: %s moved %v scrolled 25 up", step, name, a.Y-r.Y)
				}
			}
		}
		if !moved {
			t.Fatalf("step %d: no card shows on both sides of it", step)
		}
		before = after
	}
	if sc.Y > 18*(w/cover+app.cardGrid.rest[shapeUnder]+rowGap) {
		t.Error("the grid didn't scroll up to the other cards")
	}
}

// A page that comes back scrolled down, with a header above its grid,
// shows the cards it showed, where they were, from its first frame; and in
// an app that hasn't measured the cards or the grid yet, once their next
// frame has.
func TestGridRestoresItsPlace(t *testing.T) {
	app := viewApp(t, lightPalette())
	cards := manyCards(0, 600)
	cols, _ := columns(1100 - sidebarWidth - 2*pagePad - 12)
	var sc ui.ScrollState
	frames := 0
	first := map[string]bool{} // the cards the first frame back built
	page := func(sc *ui.ScrollState) func(c *ui.Context) {
		return func(c *ui.Context) {
			frames++
			ui.Scroll(c).TrackScroll(sc).Grow(1).Children(func() {
				ui.Box(c).Height(2000) // two screens and more
				extras := oddExtras(c, app, cols)
				app.grid(c, gridIn{sc: sc}, cards, func(i int, s Card) cardExtras {
					x := extras(i, s)
					// Its corner is drawn as the card is built.
					x.corner = func() {
						if frames == 1 {
							first[s.Title] = true
						}
					}
					return x
				})
			})
		}
	}
	tt := ui.NewTester(page(&sc), 1100, 700)
	tt.Frame()
	// Scrolled down as the user does, the grid builds each row on the way.
	for sc.Y < 12000 {
		sc.Y += 500
		tt.Frame()
	}
	want := shownCards(tt, 700)
	if len(want) == 0 {
		t.Fatal("nothing shows scrolled down")
	}
	// The page comes back with a new container and grid, as after the
	// player.
	back := func(cold bool) {
		t.Helper()
		frames = 0
		clear(first)
		tt := ui.NewTester(page(&sc), 1100, 700)
		tt.Frame()
		for name, r := range want {
			if !cold && !first[name] {
				t.Errorf("%s isn't built in the first frame back", name)
			}
			got, ok := tt.AccessByRole(ui.RoleButton, name)
			if !ok {
				t.Fatalf("%s doesn't show back on the page", name)
			}
			if abs32(got.Bounds.Y-r.Y) > 1 || got.Bounds.X != r.X {
				t.Errorf("%s is at %+v back on the page, was at %+v", name, got.Bounds, r)
			}
		}
	}
	back(false)
	// In an app that knows nothing of them.
	app.cardGrid = cardGrid{}
	back(true)
}

// Two grids in one scroll container, beginning with the same card, as a
// section and the list of a collection's page may, each come back where
// they were.
func TestGridsRestoreTheirPlaces(t *testing.T) {
	app := viewApp(t, lightPalette())
	section := manyCards(0, 40)
	for i := range section {
		section[i].Title = "甲" + section[i].Title
	}
	cards := manyCards(0, 600)
	var sc ui.ScrollState
	frames := 0
	first := map[string]bool{} // the cards the first frame back built
	extras := func(i int, s Card) cardExtras {
		x := episodesExtras(i, s)
		x.corner = func() {
			if frames == 1 {
				first[s.Title] = true
			}
		}
		return x
	}
	page := func(c *ui.Context) {
		frames++
		ui.Scroll(c).TrackScroll(&sc).Grow(1).Children(func() {
			ui.Box(c).Height(1500)
			app.grid(c, gridIn{&sc, "section0"}, section, extras)
			ui.Box(c).Height(1500)
			app.grid(c, gridIn{&sc, "results"}, cards, extras)
		})
	}
	tt := ui.NewTester(page, 1100, 700)
	tt.Frame()
	var marks []float32
	var wants []map[string]ui.Rect
	for _, to := range []float32{4000, 20000} {
		for sc.Y < to {
			sc.Y += 500
			tt.Frame()
		}
		marks = append(marks, sc.Y)
		wants = append(wants, shownCards(tt, 700))
	}
	for k, want := range wants {
		if len(want) == 0 {
			t.Fatalf("nothing shows scrolled to %v", marks[k])
		}
		sc.Y = marks[k]
		frames = 0
		clear(first)
		tt2 := ui.NewTester(page, 1100, 700)
		tt2.Frame()
		for name, r := range want {
			if !first[name] {
				t.Errorf("%s isn't built in the first frame back to %v", name, marks[k])
			}
			got, ok := tt2.AccessByRole(ui.RoleButton, name)
			if !ok {
				t.Fatalf("%s doesn't show back at %v", name, marks[k])
			}
			if abs32(got.Bounds.Y-r.Y) > 1 || got.Bounds.X != r.X {
				t.Errorf("%s is at %+v back at %v, was at %+v", name, got.Bounds, marks[k], r)
			}
		}
	}
}

// The card with the keyboard focus keeps it scrolled away, and Tab goes on
// from it to the next, in a row the grid had left unbuilt.
func TestGridKeepsTheFocus(t *testing.T) {
	app := viewApp(t, lightPalette())
	cards := manyCards(0, 600)
	cols, _ := columns(1100 - sidebarWidth - 2*pagePad - 12)
	var sc ui.ScrollState
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).TrackScroll(&sc).Grow(1).Children(func() {
			app.grid(c, gridIn{sc: &sc}, cards, func(i int, s Card) cardExtras {
				x := episodesExtras(i, s)
				x.onClick = func() {} // a click only focuses the card
				return x
			})
		})
	}, 1100, 700)
	tt.Frame()
	// The last card of the first row showing two screens down.
	sc.Y = 1400
	tt.Frame()
	var row int
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Bounds.H > 0 {
			k, _ := strconv.Atoi(a.Name[len("短剧"):])
			row = k / cols
			break
		}
	}
	name := fmt.Sprint("短剧", row*cols+cols-1)
	next := fmt.Sprint("短剧", (row+1)*cols)
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused(name) {
		t.Fatalf("%s doesn't take the focus", name)
	}
	// Up to the top, where the rows after it are left unbuilt.
	sc.Y = 0
	tt.Frame()
	if !tt.Focused(name) {
		t.Fatal("the card lost the focus scrolled away")
	}
	if !tt.HasText(next) {
		t.Fatalf("%s, after the card with the focus, isn't built", next)
	}
	if tt.HasText(fmt.Sprint("短剧", (row+2)*cols)) {
		t.Fatal("the grid builds the rows after the focus too far")
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused(next) {
		t.Errorf("Tab doesn't go on from %s to %s", name, next)
	}
	if r, _ := tt.Find(next); r.Y < 0 || r.Y > 700 {
		t.Errorf("%s with the focus is at %v, out of the window", next, r.Y)
	}
}

// Scrolled to the end, the grid's page loads the next.
func TestGridLoadsMoreAtTheEnd(t *testing.T) {
	done := make(chan func(), 8)
	var calls atomic.Int32
	src := &sourcetest.Source{
		InfoData: source.Info{ID: "a"},
		OnCollection: func(_ context.Context, r source.CollectionRequest) (*source.CollectionPage, error) {
			calls.Add(1)
			from, _ := strconv.Atoi(r.Cursor)
			return &source.CollectionPage{Items: manyCards(from, 120), Cursor: strconv.Itoa(from + 120)}, nil
		},
	}
	app := collectionApp(t, src, func(fn func()) { done <- fn })
	drain := drainer(t, done)
	cs := app.Col("list")
	tt := ui.NewTester(func(c *ui.Context) { app.collectionPage(c, cs, false) }, 1100, 700)
	tt.Frame()
	drain()
	tt.Frame()
	// A page with too little to scroll yet may load the next at once.
	for int(calls.Load()) > len(cs.Results.Items)/120 {
		drain()
		tt.Frame()
	}
	loaded := len(cs.Results.Items)
	if n := builtCards(tt); n == 0 || n > 60 {
		t.Errorf("%d cards built of %d", n, loaded)
	}
	sc := scrollOf(&cs.Results)
	if sc.MaxY < 2*700 {
		t.Fatalf("the page scrolls %v", sc.MaxY)
	}
	if int(calls.Load()) != loaded/120 {
		t.Fatal("the page loads more at its top")
	}
	sc.Y = sc.MaxY
	tt.Frame()
	drain()
	tt.Frame()
	if n := len(cs.Results.Items); n != loaded+120 {
		t.Fatalf("%d items scrolled to the end of %d", n, loaded)
	}
	if !tt.HasText(fmt.Sprint("短剧", loaded-4)) {
		t.Error("the last cards loaded before don't show at the end")
	}
}

func abs32(v float32) float32 { return max(v, -v) }

// BenchmarkGridFrame builds a frame of a grid of 600 cards scrolled half
// way.
func BenchmarkGridFrame(b *testing.B) {
	app := viewApp(&testing.T{}, lightPalette())
	cards := manyCards(0, 600)
	var sc ui.ScrollState
	tt := ui.NewTester(gridView(app, &sc, cards), 1100, 700)
	tt.Frame()
	sc.Y = sc.MaxY / 2
	tt.Frame()
	n := builtCards(tt)
	b.ReportAllocs()
	for b.Loop() {
		tt.Frame()
	}
	b.ReportMetric(float64(n), "cards")
}

// BenchmarkGridScroll scrolls a grid of 600 cards 8 DIPs a frame.
func BenchmarkGridScroll(b *testing.B) {
	app := viewApp(&testing.T{}, lightPalette())
	cards := manyCards(0, 600)
	var sc ui.ScrollState
	builds := 0
	view := gridView(app, &sc, cards)
	tt := ui.NewTester(func(c *ui.Context) { builds++; view(c) }, 1100, 700)
	tt.Frame()
	builds = 0
	b.ReportAllocs()
	for b.Loop() {
		sc.Y += 8
		if sc.Y >= sc.MaxY {
			sc.Y = 0
		}
		tt.Frame()
	}
	b.ReportMetric(float64(builds)/float64(b.N), "builds/op")
}
