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
// lines whatever its length, and the line under it one of noteLine, so
// cards of a shape are all as much taller than their covers.
type cardShape string

const (
	shapeBare    cardShape = "bare"    // nothing
	shapeNote    cardShape = "note"    // the note
	shapeRank    cardShape = "rank"    // the place in a ranking, and the note
	shapeRecord  cardShape = "record"  // the source of a record
	shapeWatched cardShape = "watched" // how much was watched, and the source
	shapeUnder   cardShape = "under"   // something else
)

// shapeRests is about how much taller than its cover a card of each shape
// is, for a grid's first frame. Text may not keep to its line height to
// the fraction of a DIP in every font, so the grid measures a card of each
// shape as it builds (cardGrid.rest).
var shapeRests = map[cardShape]float32{
	shapeBare:    cardText,
	shapeNote:    cardText + 3 + noteLine,
	shapeRank:    cardText + 3 + noteLine,
	shapeRecord:  cardText + 3 + noteLine,
	shapeWatched: cardText + 3 + watchBarHeight + 3 + noteLine,
	shapeUnder:   cardText + 3 + noteLine,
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
	places  map[gridIn]*gridAt
	focused string
}

// gridIn is the scroll container a grid is in, by its scroll state, or
// none, and a name telling the grid from the others in it.
type gridIn struct {
	sc   *ui.ScrollState
	name string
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

// top returns where in the window the rows of a grid in in not laid out
// yet go, b being where the grid was in the last frame: as the last frame
// laid it out, or, in its first frame, as far up as its container scrolled
// from where the grid was last there.
func (g *cardGrid) top(in gridIn, b ui.Rect) float32 {
	fresh := b.W == 0 && b.H == 0
	sc := in.sc
	if sc == nil {
		return ternary[float32](fresh, 0, b.Y)
	}
	if g.places == nil {
		g.places = map[gridIn]*gridAt{}
	}
	at := g.places[in]
	if at == nil {
		if len(g.places) > 1000 {
			clear(g.places)
		}
		at = &gridAt{y: sc.Y}
		g.places[in] = at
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
// others are spaces as tall as their cards. in is the scroll container the
// grid is in, which with where the grid was in it places the rows in the
// grid's first frame, before it has been laid out.
func (app *App) grid(c *ui.Context, in gridIn, cards []Card, extras func(i int, s Card) cardExtras) {
	if len(cards) == 0 {
		return
	}
	n, w := columns(app.contentWidth(c))
	_, h := c.Size()
	g := &app.cardGrid
	full := float32(n)*w + float32(n-1)*cardGap
	col := ui.Column(c).Gap(rowGap)
	top := g.top(in, col.LayoutBounds())
	// The rows' heights; the row of the card with the focus, built with
	// those beside it, which Tab and Shift+Tab go on to; and for each shape
	// no card of was measured yet, the row with one nearest the view,
	// built to measure it.
	rows := (len(cards) + n - 1) / n
	heights := make([]float32, rows)
	focus := -2
	type pick struct {
		row  int
		dist float32
	}
	var unmeasured map[cardShape]pick
	y := top
	for r := range rows {
		rest := float32(0)
		for i := r * n; i < min((r+1)*n, len(cards)); i++ {
			x := extras(i, cards[i])
			shape := shapeOf(cards[i], x)
			rest = max(rest, g.restOf(shape))
			if g.focused != "" && cardKey(cards[i], x) == g.focused {
				focus = r
			}
			if _, ok := g.rest[shape]; !ok {
				if unmeasured == nil {
					unmeasured = map[cardShape]pick{}
				}
				d := max(y-h, -y, 0) // from the window
				if p, ok := unmeasured[shape]; !ok || d < p.dist {
					unmeasured[shape] = pick{r, d}
				}
			}
		}
		heights[r] = w/cover + rest
		y += heights[r] + rowGap
	}
	measure := map[int]bool{}
	for _, p := range unmeasured {
		measure[p.row] = true
	}
	col.Children(func() {
		y := top
		for r, height := range heights {
			start, end := r*n, min((r+1)*n, len(cards))
			row := ui.Row(c.Key(start)).Gap(cardGap).AlignItems(ui.Start)
			// InViewMargin builds the frame again as the row comes near.
			near := row.InViewMargin(h)
			if rb := row.LayoutBounds(); rb.W == 0 && rb.H == 0 {
				near = y+height > -h && y < 2*h
			}
			built := ui.Local(row, "built", func() bool { return false })
			if measure[r] && !*built {
				// Measured as the next frame builds it.
				c.Invalidate()
			}
			*built = near || r >= focus-1 && r <= focus+1 || measure[r]
			if *built {
				row.Children(func() {
					for i := start; i < end; i++ {
						app.card(c, cards[i], w, extras(i, cards[i]))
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
