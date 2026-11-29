package ui

import (
	"github.com/egoist/mygo/ui"
)

const (
	// rowGap is the space between the rows of a grid of cards.
	rowGap = 28
	// cover is the aspect ratio of a card's cover.
	cover = 3.0 / 4
	// bareRest is how much taller than its cover a card with nothing under
	// its title is: the gap and the two lines of the title.
	bareRest = 9 + 2*titleLine
	// lineRest is a guess of it for a card with a line under its title,
	// until one is measured.
	lineRest = bareRest + 3 + 16
)

// cardGrid is what the grids of cards keep between frames: how much taller
// than its cover each card was, so that the rows a grid leaves unbuilt take
// the room their cards would, and the card holding the keyboard focus,
// whose row is built wherever it is.
type cardGrid struct {
	// rest is how much taller than its cover a card was, by restKey, and
	// usual the last measured of a card with nothing under its title and
	// of one with a line there, for the cards not built yet.
	rest    map[string]float32
	usual   [2]float32
	focused string
}

// cardKey tells a card from the others of a page.
func cardKey(s Card, x cardExtras) string { return x.source + "\x00" + s.ID }

// hasLine tells a card shows a line under its title.
func hasLine(s Card, x cardExtras) bool { return x.under != nil || s.Note != "" }

// restKey tells a card's rest apart from that of the same card on a page
// drawing something else under its title.
func restKey(s Card, x cardExtras) string {
	if x.under != nil {
		return cardKey(s, x) + "\x00under"
	}
	return cardKey(s, x)
}

// measured notes how tall the card in box was in the last frame.
func (g *cardGrid) measured(box ui.Element, s Card, x cardExtras) {
	b := box.LayoutBounds()
	if b.W <= 0 || b.H <= 0 {
		return
	}
	r := b.H - b.W/cover
	if g.rest == nil || len(g.rest) > 20000 {
		g.rest = map[string]float32{}
	}
	g.rest[restKey(s, x)] = r
	g.usual[b2i(hasLine(s, x))] = r
}

// restOf is how much taller than its cover a card is: as measured, or as
// the others like it were.
func (g *cardGrid) restOf(s Card, x cardExtras) float32 {
	if r, ok := g.rest[restKey(s, x)]; ok {
		return r
	}
	line := hasLine(s, x)
	if u := g.usual[b2i(line)]; u > 0 {
		return u
	}
	return ternary[float32](line, lineRest, bareRest)
}

// focus notes whether the card key has the keyboard focus.
func (g *cardGrid) focus(key string, on bool) {
	if on {
		g.focused = key
	} else if g.focused == key {
		g.focused = ""
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// grid lays cards out in rows that fill the width. It builds only the rows
// within a screen of the view, and the row of the card with the keyboard
// focus, so that a long list builds as fast as a short one: the
// others are spaces as tall as their cards. sc is the scroll state of the
// container the grid is in, or nil, which places the rows in the grid's
// first frame, before it has been laid out.
func (app *App) grid(c *ui.Context, sc *ui.ScrollState, cards []Card, extras func(i int, s Card) cardExtras) {
	n, w := columns(app.contentWidth(c))
	_, h := c.Size()
	g := &app.cardGrid
	full := float32(n)*w + float32(n-1)*cardGap
	col := ui.Column(c).Gap(rowGap)
	// Where the rows not laid out yet go in the window, from where the
	// grid was, or, in its first frame, as far up as its container
	// scrolled.
	b := col.LayoutBounds()
	y := b.Y
	if b.W == 0 && b.H == 0 {
		y = 0
		if sc != nil {
			y = -sc.Y
		}
	}
	xs := make([]cardExtras, n)
	col.Children(func() {
		for start := 0; start < len(cards); start += n {
			end := min(start+n, len(cards))
			rest, focused := float32(0), false
			for i := start; i < end; i++ {
				x := extras(i, cards[i])
				xs[i-start] = x
				rest = max(rest, g.restOf(cards[i], x))
				focused = focused || g.focused != "" && g.focused == cardKey(cards[i], x)
			}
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
				row.Width(full).Height(height)
			}
			y += height + rowGap
		}
	})
}
