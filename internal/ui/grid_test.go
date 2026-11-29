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
		ui.Scroll(c).TrackScroll(sc).Grow(1).Children(func() { app.grid(c, sc, cards, episodesExtras) })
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

// A grid that comes back scrolled down shows the cards it showed, where
// they were.
func TestGridRestoresItsPlace(t *testing.T) {
	app := viewApp(t, lightPalette())
	cards := manyCards(0, 600)
	var sc ui.ScrollState
	tt := ui.NewTester(gridView(app, &sc, cards), 1100, 700)
	tt.Frame()
	// Scrolled down as the user does, the grid builds each row on the way.
	for sc.Y < 12000 {
		sc.Y += 500
		tt.Frame()
	}
	want := map[string]ui.Rect{}
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Bounds.H > 0 {
			want[a.Name] = a.Bounds
		}
	}
	if len(want) == 0 {
		t.Fatal("nothing shows scrolled down")
	}
	// The page comes back with a new container and grid, as after the
	// player.
	back := ui.ScrollState{Y: sc.Y}
	first := map[string]bool{} // the cards its first frame built
	frames := 0
	tt2 := ui.NewTester(func(c *ui.Context) {
		frames++
		ui.Scroll(c).TrackScroll(&back).Grow(1).Children(func() {
			app.grid(c, &back, cards, func(i int, s Card) cardExtras {
				x := episodesExtras(i, s)
				// Its corner is drawn as the card is built.
				x.corner = func() {
					if frames == 1 {
						first[s.Title] = true
					}
				}
				return x
			})
		})
	}, 1100, 700)
	tt2.Frame()
	for name, r := range want {
		if !first[name] {
			t.Errorf("%s isn't built in the first frame back", name)
		}
		got, ok := tt2.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("%s doesn't show back on the page", name)
		}
		if got.Bounds != r {
			t.Errorf("%s is at %+v back on the page, was at %+v", name, got.Bounds, r)
		}
	}
}

// The card with the keyboard focus keeps it scrolled away.
func TestGridKeepsTheFocus(t *testing.T) {
	app := viewApp(t, lightPalette())
	cards := manyCards(0, 600)
	var sc ui.ScrollState
	tt := ui.NewTester(gridView(app, &sc, cards), 1100, 700)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("短剧0") {
		t.Fatal("Tab doesn't reach the first card")
	}
	sc.Y = 20000
	tt.Frame()
	if !tt.Focused("短剧0") {
		t.Error("the card lost the focus scrolled away")
	}
	// Tab goes on to the next card, which the grid builds again.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("短剧1") {
		t.Error("Tab doesn't go on to the next card")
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
