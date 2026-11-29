package ui

import (
	"github.com/egoist/mygo/ui"
)

const (
	// rowGap is the space between the rows of a grid of cards.
	rowGap = 28
	// cover is the aspect ratio of a card's cover.
	cover = 3.0 / 4
)

// cardShape is what a card draws under its title. A card's title takes two
// lines whatever its length and the line under it one, so cards of a shape
// are all as much taller than their covers.
type cardShape string

const (
	shapeBare    cardShape = "bare"    // nothing
	shapeNote    cardShape = "note"    // the note
	shapeRank    cardShape = "rank"    // the place in a ranking, and the note
	shapeRecord  cardShape = "record"  // the source of a record
	shapeWatched cardShape = "watched" // how much was watched, and the source
	shapeUnder   cardShape = "under"   // something else
)

// shapeRests is how much taller than its cover a card of each shape is, as
// measured, for the shapes no card of has been built yet.
var shapeRests = map[cardShape]float32{
	shapeBare:    9 + 2*titleLine,
	shapeNote:    61.543945,
	shapeRank:    60.95508,
	shapeRecord:  61.285065,
	shapeWatched: 71.285065,
	shapeUnder:   61.543945,
}

// shapeOf is the shape of a card with extras x.
func shapeOf(s Card, x cardExtras) cardShape {
	switch {
	case x.shape != "":
		return x.shape
	case x.under != nil:
		return shapeUnder
	case s.Note != "":
		return shapeNote
	}
	return shapeBare
}

// cardGrid is what the grids of cards keep between frames: how much taller
// than its cover a card of each shape was, so that the rows a grid leaves
// unbuilt take the room their cards would; where each grid was in its
// scroll container, to place its rows as it comes back; and the card
// holding the keyboard focus, whose row and those beside it are built
// wherever they are.
type cardGrid struct {
	rest    map[cardShape]float32
	places  map[gridPlace]*gridAt
	focused string
}

// gridPlace tells a grid in a scroll container from the others there: by
// the key of its first card.
type gridPlace struct {
	sc    *ui.ScrollState
	first string
}

// gridAt is where a grid was: top is its top in the window, laid out
// scrolled to y, which the last frame built it scrolled to.
type gridAt struct{ top, y float32 }

// cardKey tells a card from the others of a page.
func cardKey(s Card, x cardExtras) string { return x.source + "\x00" + s.ID }

// measured notes how tall the card in box, of shape, was in the last frame.
func (g *cardGrid) measured(box ui.Element, shape cardShape) {
	b := box.LayoutBounds()
	if b.W <= 0 || b.H <= 0 {
		return
	}
	if g.rest == nil {
		g.rest = map[cardShape]float32{}
	}
	g.rest[shape] = b.H - b.W/cover
}

// restOf is how much taller than its cover a card of shape is.
func (g *cardGrid) restOf(shape cardShape) float32 {
	if r, ok := g.rest[shape]; ok {
		return r
	}
	return shapeRests[shape]
}

// focus notes whether the card key has the keyboard focus.
func (g *cardGrid) focus(key string, on bool) {
	if on {
		g.focused = key
	} else if g.focused == key {
		g.focused = ""
	}
}

// top returns where in the window the rows of a grid not laid out yet go,
// built scrolled to sc, b being where the grid was in the last frame: as
// the last frame laid it out, or, in its first frame, as far up as its
// container scrolled from where the grid was last there.
func (g *cardGrid) top(sc *ui.ScrollState, first string, b ui.Rect) float32 {
	fresh := b.W == 0 && b.H == 0
	if sc == nil {
		return ternary[float32](fresh, 0, b.Y)
	}
	if g.places == nil {
		g.places = map[gridPlace]*gridAt{}
	}
	k := gridPlace{sc, first}
	at := g.places[k]
	if at == nil {
		if len(g.places) > 1000 {
			clear(g.places)
		}
		at = &gridAt{}
		g.places[k] = at
	}
	if !fresh {
		at.top = b.Y + at.y
	}
	at.y = sc.Y
	return at.top - sc.Y
}

// grid lays cards out in rows that fill the width. It builds only the rows
// within a screen of the view, and the rows of and beside the card with the
// keyboard focus, so that a long list builds as fast as a short one: the
// others are spaces as tall as their cards. sc is the scroll state of the
// container the grid is in, or nil, which with where the grid was in it
// places the rows in the grid's first frame, before it has been laid out.
func (app *App) grid(c *ui.Context, sc *ui.ScrollState, cards []Card, extras func(i int, s Card) cardExtras) {
	n, w := columns(app.contentWidth(c))
	_, h := c.Size()
	g := &app.cardGrid
	full := float32(n)*w + float32(n-1)*cardGap
	col := ui.Column(c).Gap(rowGap)
	if len(cards) == 0 {
		return
	}
	y := g.top(sc, cardKey(cards[0], extras(0, cards[0])), col.LayoutBounds())
	// The row of the card with the focus, and those beside it, which Tab
	// and Shift+Tab go on to.
	focus := -2
	if g.focused != "" {
		for i, s := range cards {
			if cardKey(s, extras(i, s)) == g.focused {
				focus = i / n
				break
			}
		}
	}
	xs := make([]cardExtras, n)
	col.Children(func() {
		for start := 0; start < len(cards); start += n {
			end := min(start+n, len(cards))
			rest := float32(0)
			for i := start; i < end; i++ {
				x := extras(i, cards[i])
				xs[i-start] = x
				rest = max(rest, g.restOf(shapeOf(cards[i], x)))
			}
			focused := start/n >= focus-1 && start/n <= focus+1
			height := w/cover + rest
			row := ui.Row(c.Key(start)).Gap(cardGap).AlignItems(ui.Start)
			// InViewMargin builds the frame again as the row comes near.
			near := row.InViewMargin(h)
			if rb := row.LayoutBounds(); rb.W == 0 && rb.H == 0 {
				near = y+height > -h && y < 2*h
			}
			if near || focused {
				row.Children(func() {
					for i := start; i < end; i++ {
						app.card(c, cards[i], w, xs[i-start])
					}
				})
			} else {
				// The cards of the rows left unbuilt are not in the
				// accessibility tree either: assistive technology moving on
				// from the last card built scrolls to it, which builds those
				// after it.
				row.Width(full).Height(height)
			}
			y += height + rowGap
		}
	})
}
