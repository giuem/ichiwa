package ui

import (
	"fmt"
	"strings"

	core "github.com/giuem/ichiwa/internal/app"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"github.com/giuem/ichiwa/internal/source"
)

const (
	// titleLine is the line height of a card's title. Titles always take
	// two lines of room so cards in a row line up whatever their length.
	titleLine = 18
	// noteLine is the line height of the line under a card's title, so
	// that cards of a shape are as tall in any font (cardShape).
	noteLine = 14
	// posterGap is the space between a card's cover and its title.
	posterGap = 9
	// cardText is how much taller than its cover a card with nothing
	// under its title is: the gap and the two lines of the title.
	cardText = posterGap + 2*titleLine
)

// header draws a page's bar and its large title, over content that does
// not scroll; scrollPage lays out one that does in the same place.
func (app *App) header(c *ui.Context, title, subtitle string, tools func()) {
	app.pageHeader(c, "", title, subtitle, nil, tools)
}

// pageHeader is header with lead at the bar's start, as a back button,
// and eyebrow over the title.
func (app *App) pageHeader(c *ui.Context, eyebrow, title, subtitle string, lead, tools func()) {
	app.tell(c, title)
	bar := app.pageBar(c, title, 0, false, lead, tools)
	if top := app.insets.top; top > 0 {
		bar.Margin(-top, 0, 0, 0) // under the status bar
	}
	ui.Column(c).Padding(0, app.m().pagePad).Children(func() { app.largeTitle(c, eyebrow, title, subtitle) })
}

// pageBar is the bar along a page's top, which drags the window: lead,
// the title, small, as much as shown, and tools. Frosted, it frosts what
// scrolls under it.
func (app *App) pageBar(c *ui.Context, title string, shown float32, frosted bool, lead, tools func()) ui.Element {
	if app.form.touch() {
		return app.navBar(c, title, shown, frosted, lead, tools)
	}
	p := app.pal
	// Its controls line up with the window's buttons.
	bar := ui.Row(c.Key("bar")).Height(app.barHeight(c)).PaddingX(app.m().pagePad - 8).
		Gap(6).AlignItems(ui.Center).Shrink(0).DragWindow()
	if frosted {
		bar.Material(glass.ScrollEdge{Hard: true, Background: p.bg})
	}
	bar.Children(func() {
		if lead != nil {
			lead()
		}
		ui.Text(c, title).FontSize(app.m().barText).Bold().TextColor(p.text).SingleLine().Grow(1).Shrink(1).
			Margin(0, 0, 0, ternary[float32](lead != nil, 0, 8)).Opacity(shown).AccessHidden(true)
		if tools != nil {
			tools()
		}
	})
	return bar
}

// navBar is pageBar on a touch screen, as iOS's navigation bar: from the
// screen's top, under the status bar, its buttons at its ends and the
// title in its middle.
func (app *App) navBar(c *ui.Context, title string, shown float32, frosted bool, lead, tools func()) ui.Element {
	p := app.pal
	m := app.m()
	top, bh := app.insets.top, app.barHeight(c)
	bar := ui.Row(c.Key("bar")).Height(top+bh).Padding(top, m.pagePad, 0).Gap(8).AlignItems(ui.Center).Shrink(0)
	if frosted {
		bar.Material(glass.ScrollEdge{Hard: true, Background: p.bg})
	}
	bar.Children(func() {
		if lead != nil {
			lead()
		}
		ui.Spacer(c)
		if tools != nil {
			tools()
		}
		side := m.pagePad + m.hit + 8
		ui.Row(c).Absolute().Top(top).Left(side).Right(side).Height(bh).Justify(ui.Center).AlignItems(ui.Center).PassThrough().Children(func() {
			ui.Text(c, title).FontSize(m.barText).FontWeight(600).TextColor(p.text).SingleLine().Shrink(1).Opacity(shown).AccessHidden(true)
		})
	})
	return bar
}

// barButton is a button of a page's bar showing icon, size DIPs: round,
// quiet, with a pointer; for a finger, a disc of glass, as iOS's bars have.
func (app *App) barButton(c *ui.Context, icon *ui.SVG, size float32, label string) ui.Element {
	if !app.form.touch() {
		return iconButton(c, icon, size, app.pal.muted, label)
	}
	side := app.m().hit
	b := ui.ButtonBase(c).Size(side, side).Shrink(0).Center().Radius(999).Label(label).TextColor(app.pal.text).
		Material(glass.Glass{Interactive: true})
	b.Children(func() { ui.Icon(c, icon).Size(20, 20) })
	return b
}

// barHeight is the height of the bar along the top of a page: the title
// bar's, and room for the controls in it.
func (app *App) barHeight(c *ui.Context) float32 {
	m := app.m()
	return max(c.TitleBar().Height, m.barMin) + m.barPad
}

// scrollPage lays a page out as macOS does: its content, the large title
// first, scrolls under a bar along the window's top, which once the
// content has gone under it frosts it and shows the title small. lead
// goes at the bar's start, as a back button, and tools at its end. On a
// touch screen a finger pulls the content down to refresh, when set.
func (app *App) scrollPage(c *ui.Context, key string, sc *ui.ScrollState, title string, lead, tools, refresh, body func()) {
	app.tell(c, title)
	app.scrollTop = sc
	m := app.m()
	// On a touch screen the page runs up under the status bar.
	top := app.insets.top
	bh := top + app.barHeight(c)
	page := ui.Box(c.Key(key)).Grow(1)
	if top > 0 {
		page.Margin(-top, 0, 0, 0)
	}
	page.Children(func() {
		scroll := ui.Scroll(c.Key("scroll")).TrackScroll(sc).Fill().Padding(bh, m.pagePad, 24+app.tabClear).ScrollbarInsets(bh, 0, app.tabClear, 0)
		// What refreshes starts over, its page loading in place of this
		// one: the indicator goes as it does.
		if refresh != nil && app.form.touch() && scroll.PullToRefresh(&app.pull) {
			refresh()
			app.pull.Refreshing = false
		}
		scroll.Children(body)
		// The title shows small as the large one goes under the bar. Y
		// may be set past the end, to follow it.
		y := min(sc.Y, sc.MaxY)
		shown := min(max((y-4*m.title/5)/16, 0), 1)
		app.pageBar(c, title, shown, y > 0.5, lead, tools).Absolute().Top(0).Left(0).Right(0)
	})
}

// largeTitle is a page's title at the top of its content, which scrolls
// under the page's bar, under eyebrow, what it belongs to, if any.
func (app *App) largeTitle(c *ui.Context, eyebrow, title, subtitle string) {
	p := app.pal
	ui.Column(c).Gap(4).Padding(0, 0, 20).Children(func() {
		if eyebrow != "" {
			app.eyebrow(c, eyebrow).Margin(0, 0, 2)
		}
		ui.Text(c, title).FontSize(app.m().title).FontWeight(app.m().titleWeight).TextColor(p.text).Role(ui.RoleHeading).Level(1)
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(13).TextColor(p.muted)
		}
	})
}

// srcName is the name of the source shown, which its pages' titles
// belong to; "" with none.
func (app *App) srcName() string {
	if app.Src == nil {
		return ""
	}
	return app.Src.Info().Name
}

// tell has screen readers read a page's title as the page changes, which
// moves no keyboard focus that would bring it.
func (app *App) tell(c *ui.Context, title string) {
	if title != app.Told {
		app.Told = title
		c.Announce(title)
	}
}

// centered shows a message in the middle of a page, with a button that
// tries again when retry is set: a failure, read out as it appears.
func (app *App) centered(c *ui.Context, icon *ui.SVG, title, detail string, retry func()) {
	if retry != nil {
		app.centeredAction(c, icon, title, detail, iconRefresh, "重试", retry)
	} else {
		app.centeredAction(c, icon, title, detail, nil, "", nil)
	}
}

// setupNeeded is what a source shows while its settings are not filled
// in, or are wrong (§10, §14): why, and a way to them.
func (app *App) setupNeeded(c *ui.Context, title, detail string) {
	id := app.Src.Info().ID
	app.centeredAction(c, iconSliders, title, detail, iconSliders, "打开设置", func() { app.OpenSettings(id) })
}

// centeredAction is centered with a button of another action.
func (app *App) centeredAction(c *ui.Context, icon *ui.SVG, title, detail string, actionIcon *ui.SVG, label string, retry func()) {
	p := app.pal
	ui.Column(c).Grow(1).Center().Gap(10).Padding(40, 40, 40+app.tabClear).Children(func() {
		app.emblem(c, icon)
		message := ui.Column(c).Gap(10).AlignItems(ui.Center)
		if retry != nil {
			message.Role(ui.RoleAlert)
		}
		message.Children(func() {
			ui.Text(c, title).FontSize(16).Bold().TextColor(p.text)
			if detail != "" {
				ui.Text(c, detail).FontSize(13).TextColor(p.muted).TextAlign(ui.Center).MaxWidth(420)
			}
		})
		if retry != nil {
			app.button(c, pillPrimary, actionIcon, label).Margin(10, 0, 0).OnClick(retry)
		}
	})
}

// emblem is the icon over a centered message, in the accent on a disc
// of it.
func (app *App) emblem(c *ui.Context, icon *ui.SVG) {
	p := app.pal
	ui.Box(c).Size(72, 72).Radius(999).Background(p.accentSoft).Border(1, p.accent.Alpha(0.14)).Center().Margin(0, 0, 8).Children(func() {
		ui.Icon(c, icon).Size(28, 28).TextColor(p.accent)
	})
}

// contentWidth is how wide a page's content is: the window's, but for the
// sidebar, the page's sides and the scroll bar.
func (app *App) contentWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	m := app.m()
	return w - app.insets.left - app.insets.right - m.sidebar - 2*m.pagePad - m.scrollbar
}

// poster draws a cover of the source sourceID, fading it in over a placeholder as it loads. It is
// always beside the title, so assistive technology skips it.
func (app *App) poster(c *ui.Context, sourceID, url, title string, radius float32) ui.Element {
	box, _ := app.cover(c, sourceID, url, title, radius, 1)
	return box
}

// cover is poster with its picture zoomed in by zoom within its frame. It
// returns how far the picture has faded in too.
func (app *App) cover(c *ui.Context, sourceID, url, title string, radius, zoom float32) (ui.Element, float32) {
	p := app.pal
	box := ui.Box(c).AspectRatio(cover).Radius(radius).Clip()
	bmp := app.posters.Get(sourceID, url)
	in := artIn(box, bmp)
	if in < 1 {
		box.Gradient(p.surface, p.panel, 160)
	}
	box.Children(func() {
		if in < 1 {
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Opacity(1 - in).AccessHidden(true).Children(func() {
				ui.Text(c, firstRune(title)).FontSize(26).Bold().TextColor(p.faint)
			})
		}
		if bmp != nil {
			img := ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
			if in < 1 {
				img.Opacity(in)
			}
			if zoom != 1 {
				img.Scale(zoom, zoom)
			}
		}
	})
	return box, in
}

func firstRune(s string) string {
	for _, r := range s {
		return string(r)
	}
	return ""
}

// cardExtras is what a page adds to a drama's card.
type cardExtras struct {
	badge string // over the cover
	// under draws below the title, in place of the note, and returns what
	// screen readers read of it.
	under func() string
	// shape says what under draws, which cards drawing the same are as
	// tall as: see cardShape.
	shape cardShape
	// corner draws controls of their own at the cover's top right, shown
	// under the pointer and with the keyboard on the card, which
	// a card, being one button, could not hold inside it. A touch screen,
	// without a pointer to show them, holds them in menu, which a finger
	// held on the card opens.
	corner func()
	menu   func(m *ui.Menu)
	// onClick overrides the default click action (e.g. for cross-source records).
	onClick func()
	// source is the source of a record's card, which with its ID tells it
	// from the others (§3); "" on a page of one source.
	source string
	// watched is how much of a record's drama was watched, which a bar
	// along the cover's bottom shows; 0 for no bar.
	watched float32
}

func cardBadge(s Card) string {
	if len(s.Badges) > 0 {
		return s.Badges[0]
	}
	return ""
}

func episodesExtras(_ int, s Card) cardExtras { return cardExtras{badge: cardBadge(s)} }

func (app *App) openCard(sourceID string, s Card) { app.openFrom(sourceID, s) }

// openFrom opens a card of the source sourceID: a drama's player page, or
// a collection over the pages of its source.
func (app *App) openFrom(sourceID string, s Card) {
	if s.Kind == source.CardCollection {
		app.OpenCollectionOf(sourceID, s)
		return
	}
	app.Open(sourceID, s, -1)
}

// card is a media card in a grid: its cover and title, and the page's extras. A
// click opens it.
func (app *App) card(c *ui.Context, s Card, width float32, x cardExtras) {
	p := app.pal
	key := cardKey(s, x)
	box := ui.Box(c.Key(key)).Width(width)
	app.cardGrid.measured(box, shapeOf(s, x))
	box.Children(func() {
		b := ui.ButtonBase(c).Width(width).AlignItems(ui.Start).Cursor(ui.CursorPointer).Label(s.Title)
		app.cardGrid.focus(key, b.Focused())
		hover := b.Hovered() || b.FocusVisible()
		lift := b.AnimateTo("lift", boolf(hover), ui.Smooth)
		b.AnimatePose(ui.Pose{Scale: 1 - 0.02*boolf(b.Pressed())}, ui.Snappy)
		zoom := float32(1)
		if !c.Preferences().ReduceMotion {
			zoom += 0.06 * lift
		}
		note := s.Note
		b.Children(func() {
			ui.Column(c).Width(width).Gap(posterGap).Children(func() {
				poster, in := app.cover(c, ternary(x.source != "", x.source, app.SourceID()), s.Image, s.Title, 12, zoom)
				poster.Shadow(0, 2+10*lift, 8+18*lift, -2, p.shade.Alpha(0.35+0.65*lift)).
					Shadow(0, 12*lift, 30*lift, -10, p.glow.Alpha(0.7*lift)).Translate(0, -2*lift)
				poster.Children(func() {
					// The shade comes in with the picture: on a cover still
					// loading it would be a smear.
					if (x.badge != "" || x.watched > 0) && in > 0 {
						ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).HeightPercent(42).Gradient(ui.Transparent, black.Alpha(0.72), 180).Opacity(in)
					}
					if x.badge != "" {
						ui.Text(c, x.badge).FontSize(11.5).FontWeight(600).LetterSpacing(0.3).TextColor(p.muted.Mix(white, in)).SingleLine().
							Absolute().Left(10).Right(10).Bottom(ternary[float32](x.watched > 0, 11, 9))
					}
					if x.watched > 0 {
						ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(3).Background(white.Alpha(0.24)).Children(func() {
							ui.Box(c).Height(3).WidthPercent(100*x.watched).Gradient(p.accent, p.accent2, 90)
						})
					}
					// A play button that rises in under the pointer.
					if lift > 0.01 {
						ui.Box(c).Size(40, 40).Radius(999).Gradient(p.accent, p.accent2, 135).Center().
							Shadow(0, 6, 16, -2, p.glow).
							Absolute().Right(10).Bottom(ternary[float32](x.watched > 0, 13, 10)).Opacity(lift).Scale(0.7+0.3*lift, 0.7+0.3*lift).
							Children(func() { ui.Icon(c, iconPlayFill).Size(16, 16).TextColor(white).Margin(0, 0, 0, 2) })
					}
				})
				// The line under a title of one line goes right under it,
				// and the room of the second line to the bottom, so that
				// cards of a shape are as tall.
				ui.Column(c).Gap(3).MinHeight(shapeRests[shapeOf(s, x)] - posterGap).Children(func() {
					fullTip(c, ui.Text(c, s.Title).FontSize(13.5).FontWeight(600).
						FixedLineHeight(titleLine).MaxLines(2).TextColor(p.text), s.Title)
					if x.under != nil {
						note = x.under()
					} else if s.Note != "" {
						ui.Text(c, s.Note).FontSize(11.5).FixedLineHeight(noteLine).TextColor(p.muted).SingleLine()
					}
				})
			})
		})
		b.Description(joinNonEmpty(x.badge, note))
		if b.Clicked() {
			if x.onClick != nil {
				x.onClick()
			} else {
				app.openCard(app.SourceID(), s)
			}
		}
		if x.menu != nil && app.form.touch() {
			b.ContextMenu(x.menu)
		}
		if x.corner != nil && !app.form.touch() {
			// Under the pointer, or with the keyboard on the card or in it.
			cb := ui.Box(c.Key("corner")).Absolute().Top(8).Right(8)
			cb.Opacity(cb.AnimateTo("shown", boolf(box.Hovered() || hover || cb.FocusWithin()), ui.Smooth)).Children(x.corner)
		}
	})
}

// skeletonGrid stands in for a grid while it loads.
func (app *App) skeletonGrid(c *ui.Context, rows int) {
	s := app.shimmer(c)
	m := app.m()
	n, w := m.columns(app.contentWidth(c))
	ui.Column(c).Grow(1).Padding(4, m.pagePad, 0).Gap(m.rowGap).ClipY().Role(ui.RoleStatus).Label("加载中").Children(func() {
		for r := range rows {
			ui.Row(c.Key(r)).Gap(m.cardGap).Children(func() {
				for i := range n {
					ui.Column(c.Key(i)).Width(w).Gap(9).Children(func() {
						s.bone(c, 12).AspectRatio(cover)
						// Two title lines, as tall as a card's title.
						ui.Column(c).Height(2*titleLine).Gap(5).Padding(2, 0).Children(func() {
							s.bone(c, 4).Height(13).WidthPercent(92)
							s.bone(c, 4).Height(13).WidthPercent(float32(40 + (r*n+i)*17%35))
						})
						s.bone(c, 4).Height(10).WidthPercent(36).Margin(5, 0, 0)
					})
				}
			})
		}
	})
}

// signInFixes reports whether an error of code, of the source shown, goes
// away with a sign-in: it then shows a way to sign in (§10).
func (app *App) signInFixes(code source.ErrorCode) bool {
	return code == source.ErrSignIn && core.CanSignIn(app.Src)
}

// retryButton is the button beside an error of code: "登录" for one a
// sign-in fixes, else "重试".
func (app *App) retryButton(c *ui.Context, code source.ErrorCode, retry func()) {
	if app.signInFixes(code) {
		id := app.SourceID()
		app.button(c, pillPrimary, iconUser, "登录").OnClick(func() { app.SignIn(id) })
		return
	}
	app.button(c, pillSecondary, iconRefresh, "重试").OnClick(retry)
}

// feedFooter shows the state of a feed below its grid.
func (app *App) feedFooter(c *ui.Context, loading bool, err string, code source.ErrorCode, more bool, retry func()) {
	p := app.pal
	ui.Row(c).Height(84).Center().Gap(10).Children(func() {
		switch {
		case loading:
			ui.Spinner(c)
			ui.Text(c, "加载中").FontSize(12.5).TextColor(p.muted)
		case err != "":
			ui.Text(c, err).FontSize(12.5).TextColor(p.muted).Role(ui.RoleAlert)
			app.retryButton(c, code, retry)
		case !more:
			ui.Box(c).Width(28).Height(1).Background(p.hairline)
			ui.Text(c, "已经到底了").FontSize(12).TextColor(p.faint)
			ui.Box(c).Width(28).Height(1).Background(p.hairline)
		}
	})
}

// ---- Search ----

func (app *App) searchPage(c *ui.Context) {
	s := app.Search
	p := app.pal
	app.ShowSearch()
	if !app.form.touch() {
		app.searchHead(c)
	} else if app.searchBar(c) {
		return
	}
	if s.Shown == "" {
		app.hotBoards(c)
		return
	}
	r := &s.Results
	retry := func() { r.Err = ""; app.LoadMore(r) }
	// The focus stays in the field, so nothing else says the search is done.
	if r.Loaded && !r.Loading && r.Err == "" && s.Told != s.Shown {
		s.Told = s.Shown
		c.Announce(ternary(len(r.Items) > 0, "“"+s.Shown+"”的搜索结果已显示", "没有找到“"+s.Shown+"”"))
	}
	if len(r.Items) == 0 {
		switch {
		case r.Loading || !r.Loaded && r.Err == "":
			app.skeletonGrid(c, 2)
		case r.Err != "" && app.signInFixes(r.Code):
			app.signInNeeded(c, app.Src, "需要先登录", r.ErrText())
		case r.Err != "":
			app.centered(c, iconX, "搜索失败", r.ErrText(), retry)
		default:
			app.centered(c, iconSearch, "没有找到“"+s.Shown+"”", "换个关键词试试", nil)
		}
		return
	}
	q := s.Shown
	n, _ := app.m().columns(app.contentWidth(c))
	app.scrollTop = scrollOf(r)
	ui.Scroll(c.Key("results-"+q)).TrackScroll(scrollOf(r)).Grow(1).Padding(0, app.m().pagePad, app.tabClear).Children(func() {
		ui.Text(c, fmt.Sprintf("“%s”的搜索结果", q)).FontSize(13).TextColor(p.muted).Margin(0, 0, 16)
		app.cards(c, gridIn{scrollOf(r), "results"}, core.Visible(r, n), source.LayoutGrid)
		app.feedFooter(c, r.Loading, r.ErrText(), r.Code, r.More, retry)
	})
	app.pump(c, r)
}

// searchInput is the search's field, which searches as Enter is pressed
// and asks for suggestions as it is typed in. On a touch screen it lets go
// of the keyboard as it searches, which its return key says it does.
func (app *App) searchInput(c *ui.Context) ui.Element {
	s := app.Search
	f := ui.SearchField(c.Key("search"), &s.Query).Label("搜索").Placeholder("搜索剧名、演员、题材，回车搜索").Bind(&app.searchField)
	if app.form.touch() {
		f.Placeholder("搜索剧名、演员、题材").FocusBind(&app.searchFocus, true).ReturnKey(ui.ReturnSearch)
	}
	if s.Focus {
		app.searchField.Focus(c)
		s.Focus = false
	}
	if f.Submitted() {
		app.submitSearch(s.Query)
	}
	if f.Changed() {
		app.Typed(s.Query)
	}
	if f.FocusWithin() {
		app.suggestsOpen = true
	}
	return f
}

// submitSearch searches for q, and on a touch screen lets go of the
// keyboard, as the field's return key says it does.
func (app *App) submitSearch(q string) {
	app.RunSearch(q)
	if app.form.touch() {
		app.searchFocus = false
	}
}

// searchHead is the search's head with a pointer: the page's title, the
// field under it, and under the field the words the source suggests for
// what is typed, over the page.
func (app *App) searchHead(c *ui.Context) {
	s := app.Search
	p := app.pal
	app.pageHeader(c, app.srcName(), "搜索", "", nil, nil)
	ui.Column(c).Padding(0, app.m().pagePad, 22).Role(ui.RoleSearch).Children(func() {
		f := app.searchInput(c).MaxWidth(560).Height(40).Radius(10).FontSize(14)
		if !app.suggestsOpen || len(s.Suggests) == 0 || s.SuggestFor != strings.TrimSpace(s.Query) {
			return
		}
		c.OnShortcut(0, ui.KeyEscape, func() { app.suggestsOpen = false })
		// Over the page, below the field, as wide as it.
		w := f.Bounds().W
		ui.Overlay(c, func() {
			list := ui.Column(c.Key("suggests")).Width(ternary[float32](w > 0, w, 560)).Padding(5).Radius(12).Background(p.elevated).
				Border(1, p.hairline).Shadow(0, 12, 32, 0, p.shade).
				AttachTo(f, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(6, 0, 0, 0).
				Role(ui.RoleList).Label("搜索建议")
			if list.PressedOutside() {
				app.suggestsOpen = false
			}
			list.Children(func() {
				for i, word := range s.Suggests {
					b := ui.ButtonBase(c.Key(i)).Height(32).PaddingX(10).Radius(7).Justify(ui.Start).AlignItems(ui.Center).Gap(10).Label(word)
					pressable(b, ui.Transparent, p.hover, 0.98)
					b.Children(func() {
						ui.Icon(c, iconSearch).Size(13, 13).TextColor(p.faint)
						ui.Text(c, word).FontSize(13.5).TextColor(p.text).SingleLine()
					})
					if b.Clicked() {
						s.Query = word
						app.RunSearch(word)
					}
				}
			})
		})
	})
}

// searchBar is the search's head on a touch screen, as iOS's: the page's
// large title over the field, which goes up into the title's place as the
// search begins, with 取消 beside it, which ends it. While the field has
// the focus, the words the source suggests for what is typed show under
// it in place of the page, which it reports.
func (app *App) searchBar(c *ui.Context) bool {
	s := app.Search
	p := app.pal
	m := app.m()
	app.tell(c, "搜索")
	focused := app.searchField.FocusWithin(c)
	searching := focused || s.Shown != ""
	top := app.insets.top
	ui.Column(c.Key("search-head")).Margin(-top, 0, 0, 0).Padding(top+6, m.pagePad, 10).Role(ui.RoleSearch).Children(func() {
		if !searching {
			ui.Box(c).Height(app.barHeight(c) - 6)
			ui.Text(c, "搜索").FontSize(m.title).FontWeight(m.titleWeight).TextColor(p.text).Role(ui.RoleHeading).Level(1).Margin(0, 0, 12)
		}
		// Keyed, the field stays the same as the title goes, and keeps the
		// focus.
		ui.Row(c.Key("field")).Gap(12).AlignItems(ui.Center).Children(func() {
			app.searchInput(c).Grow(1).Height(m.hit).Radius(m.hit / 2).FontSize(17)
			if !searching {
				return
			}
			cancel := ui.ButtonBase(c.Key("cancel")).Height(m.hit).Label("取消")
			cancel.Children(func() {
				ui.Text(c, "取消").FontSize(17).TextColor(ternary(cancel.Pressed(), p.accent.Alpha(0.5), p.accent))
			})
			if cancel.Clicked() {
				s.Query = ""
				app.RunSearch("")
				app.searchFocus, app.suggestsOpen = false, false
			}
		})
	})
	if !focused || len(s.Suggests) == 0 || s.SuggestFor != strings.TrimSpace(s.Query) {
		return false
	}
	ui.Scroll(c.Key("suggests")).Grow(1).Padding(0, 0, app.tabClear).Role(ui.RoleList).Label("搜索建议").Children(func() {
		for i, word := range s.Suggests {
			b := ui.ButtonBase(c.Key(i)).Height(m.hit + 4).PaddingX(m.pagePad).Justify(ui.Start).AlignItems(ui.Center).Gap(14).Label(word)
			b.Background(ternary(b.Pressed(), p.press, ui.Transparent))
			b.Children(func() {
				ui.Icon(c, iconSearch).Size(16, 16).TextColor(p.faint)
				ui.Text(c, word).FontSize(17).TextColor(p.text).SingleLine()
			})
			if b.Clicked() {
				s.Query = word
				app.RunSearch(word)
				app.searchFocus = false
			}
		}
	})
	return true
}

// hotBoards shows the search home: its ranked sections as boards side by
// side, the others as rows of cards.
func (app *App) hotBoards(c *ui.Context) {
	s := app.Search
	p := app.pal
	m := app.m()
	hint := ternary(app.form.touch(), "输入关键词后搜索", "输入关键词后按回车")
	if !app.HasCap(source.CapSearchHome) {
		app.centered(c, iconSearch, "搜索", hint, nil)
		return
	}
	// The boards are 320 wide; on a touch screen as many as fit share its
	// width.
	boards, bw := 2, float32(320)
	if app.form.touch() {
		w := app.contentWidth(c)
		boards = max(1, int((w+20)/(bw+20)))
		bw = (w - 20*float32(boards-1)) / float32(boards)
	}
	if s.Hot == nil {
		if s.HotErr != "" && app.signInFixes(s.HotCode) {
			app.signInNeeded(c, app.Src, "需要先登录", s.HotErr)
			return
		}
		if s.HotErr != "" {
			app.centered(c, iconSearch, "搜索", hint, nil)
			return
		}
		sh := app.shimmer(c)
		ui.Row(c).Padding(0, m.pagePad).Gap(20).Role(ui.RoleStatus).Label("加载中").Children(func() {
			for i := range boards {
				sh.bone(c.Key(i), 16).Size(bw, 420)
			}
		})
		return
	}
	if s.HotFeeds == nil {
		s.HotFeeds = map[string]*Feed{}
	}
	items := func(sec Section) []Card {
		if len(sec.Items) == 0 && sec.Collection != "" {
			return app.SectionFeed(s.HotFeeds, app.Src, sec.Collection).Items
		}
		return sec.Items
	}
	n, _ := app.m().columns(app.contentWidth(c))
	app.scrollTop = &app.hotScroll
	ui.Scroll(c.Key("hot")).TrackScroll(&app.hotScroll).Grow(1).Padding(0, app.m().pagePad, 28+app.tabClear).Children(func() {
		ui.Row(c).Gap(20).AlignItems(ui.Start).Wrap().Children(func() {
			for bi, b := range s.Hot {
				if b.Layout != source.SectionRanked {
					continue
				}
				list := items(b)
				app.sheet(ui.Column(c.Key(bi)).Width(bw).Padding(18, 14, 12).Radius(18)).Gap(2).Children(func() {
					ui.Row(c).Gap(7).Padding(0, 6, 10).Children(func() {
						ui.Icon(c, iconFlame).Size(16, 16).TextColor(p.accent)
						ui.Text(c, b.Title).FontSize(15).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(2)
					})
					for i, it := range list {
						if i >= 10 {
							break
						}
						row := ui.ButtonBase(c.Key(it.ID)).MinHeight(m.hit).Gap(12).Padding(8, 8).Radius(9).AlignItems(ui.Center).Label(it.Title).Description(joinNonEmpty(fmt.Sprintf("第%d名", i+1), it.Note))
						pressable(row, ui.Transparent, p.hover.Mix(p.text, 0.02), 0.98)
						row.Children(func() {
							n := ui.Text(c, itoa(i+1)).FontSize(15).Bold().Width(18).TextAlign(ui.Center)
							n.TextColor(ternary(i < 3, p.accent, p.faint))
							fullTip(c, ui.Text(c, it.Title).FontSize(ternary[float32](app.form.touch(), 15, 13.5)).SingleLine().Grow(1).TextColor(p.text), it.Title)
							if it.Note != "" {
								ui.Text(c, it.Note).FontSize(11).TextColor(p.muted).NoWrap()
							}
						})
						if row.Clicked() {
							app.openCard(app.SourceID(), it)
						}
					}
				})
			}
		})
		for bi, b := range s.Hot {
			if b.Layout == source.SectionRanked {
				continue
			}
			list := items(b)
			if len(list) == 0 {
				continue
			}
			ui.Column(c.Key(fmt.Sprint("row", bi))).Margin(28, 0, 0).Children(func() {
				app.sectionHead(c, b.Title, "", "", nil).Margin(0, 0, 12)
				shown := list
				if b.Layout != source.SectionGrid && len(shown) > n {
					shown = shown[:n]
				}
				app.cards(c, gridIn{}, shown, source.LayoutGrid)
			})
		}
	})
}

// ---- Library ----

// The filters of the history page: everything, the dramas being watched,
// and those watched to the end.
var historyFilters = []string{"全部", "在看", "看完"}

// watchBadge says where a drama watched got to, over its cover.
func watchBadge(r *Record) string {
	if r.Done() {
		return "已看完"
	}
	return fmt.Sprintf("看到第%d集", r.Episode+1)
}

// watchedOf is how much of a drama r has watched, at least a sliver for
// a drama begun.
func watchedOf(r *Record) float32 {
	const sliver = 0.04
	if r.Episodes <= 0 {
		return sliver
	}
	done := float64(r.Episode)
	if r.Duration > 0 {
		done += min(r.Position/r.Duration, 1)
	}
	return min(max(float32(done/float64(r.Episodes)), sliver), 1)
}

// recordExtras is how the card of the record w shows: where it got to
// over the cover, how far along its bottom, and its source and when
// under the title. It opens where it got to.
func (app *App) recordExtras(c *ui.Context, w *Record) cardExtras {
	return cardExtras{
		badge:   watchBadge(w),
		watched: watchedOf(w),
		under:   func() string { return app.recordLine(c, w.Source, ago(w)) },
		shape:   shapeRecord,
		onClick: func() { app.Open(w.Source, w.Card, -1) },
		source:  w.Source,
	}
}

func (app *App) historyPage(c *ui.Context) {
	p := app.pal
	all := app.Lib.Recent()
	const title, subtitle = "继续观看", "从上次停下的地方接着看"
	if len(all) == 0 {
		app.header(c, title, subtitle, nil)
		app.centered(c, iconClock, "还没有观看记录", "看过的短剧会出现在这里", nil)
		return
	}
	recent := core.HistoryShown(all, app.historyFilter)
	cards := make([]Card, len(recent))
	for i, w := range recent {
		cards[i] = w.Card
	}
	app.scrollPage(c, "history", &app.shelf, title, nil, nil, nil, func() {
		app.largeTitle(c, "", title, subtitle)
		choices(c, "筛选观看记录").Gap(8).Margin(0, 0, 18).Children(func() {
			for i, name := range historyFilters {
				label := fmt.Sprintf("%s %d", name, len(core.HistoryShown(all, i)))
				on := i == app.historyFilter
				if radio(app.pageChip(c.Key(i), label, on), on).Label(name).Clicked() && !on {
					app.historyFilter = i
					app.shelf = ui.ScrollState{}
				}
			}
		})
		if len(recent) == 0 {
			ui.Text(c, ternary(app.historyFilter == 2, "还没有看完的剧", "没有在看的剧")).FontSize(13).TextColor(p.muted).Padding(40, 0).AlignSelf(ui.Center)
			return
		}
		app.grid(c, gridIn{&app.shelf, "history"}, cards, func(i int, s Card) cardExtras {
			w := recent[i]
			x := app.recordExtras(c, w)
			x.menu = func(m *ui.Menu) {
				if m.Item("移除记录").Chosen() {
					app.Lib.Forget(w.Ref())
				}
			}
			x.corner = func() {
				b := ui.ButtonBase(c.Key("forget")).Size(26, 26).Radius(999).Center().Border(1, white.Alpha(0.2)).Label("移除“" + s.Title + "”的记录")
				tooltip(c, b, "移除记录")
				pressable(b, black.Alpha(0.55), p.accent, 0.9)
				b.Children(func() { ui.Icon(c, iconX).Size(13, 13).TextColor(white) })
				if b.Clicked() {
					app.Lib.Forget(w.Ref())
				}
			}
			return x
		})
	})
}

func (app *App) followsPage(c *ui.Context) {
	followed := app.Lib.Followed()
	const title, subtitle = "追剧", "收藏的短剧都在这里"
	if len(followed) == 0 {
		app.header(c, title, subtitle, nil)
		app.centered(c, iconHeart, "还没有追的剧", "在播放页点“追剧”即可收藏", nil)
		return
	}
	cards := make([]Card, len(followed))
	for i, fl := range followed {
		cards[i] = fl.Card
	}
	app.scrollPage(c, "follows", &app.follows, title, nil, nil, nil, func() {
		app.largeTitle(c, "", title, subtitle)
		app.grid(c, gridIn{&app.follows, "follows"}, cards, func(i int, s Card) cardExtras {
			fl := followed[i]
			w := app.Lib.History[fl.Ref()]
			if w == nil {
				return cardExtras{
					badge:   cardBadge(s),
					under:   func() string { return app.recordLine(c, fl.Source, "还没看") },
					shape:   shapeRecord,
					onClick: func() { app.Open(fl.Source, fl.Card, -1) },
					source:  fl.Source,
				}
			}
			x := app.recordExtras(c, w)
			x.onClick = func() { app.Open(fl.Source, fl.Card, -1) }
			return x
		})
	})
}

// recordLine says under a record's card which source it is of, marked
// when it can't open now, and what else there is to say; it returns
// what screen readers read of it.
func (app *App) recordLine(c *ui.Context, sourceID, rest string) string {
	p := app.pal
	name := app.SourceName(sourceID)
	off := !app.Available(sourceID)
	ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		src := ui.Text(c, name).FontSize(11).FixedLineHeight(noteLine).FontWeight(500).SingleLine().Shrink(1)
		if off {
			src.TextColor(p.faint)
			ui.Text(c, "不可用").FontSize(10).FixedLineHeight(noteLine).FontWeight(600).TextColor(p.muted).Padding(0, 4).Radius(4).Background(p.surface).NoWrap()
		} else {
			src.TextColor(p.muted)
		}
		ui.Text(c, "·").FontSize(11).FixedLineHeight(noteLine).TextColor(p.faint)
		ui.Text(c, rest).FontSize(11).FixedLineHeight(noteLine).TextColor(p.muted).NoWrap()
	})
	return joinNonEmpty(name, ternary(off, "片源不可用", ""), rest)
}

// unavailableDialog tells that a record's source can't open it now, and
// leads to where it can be turned on.
func (app *App) unavailableDialog(c *ui.Context) {
	u := app.Unavailable
	if u != app.unavail {
		app.unavail, app.unavailOpen = u, u != nil
	}
	if u == nil {
		return
	}
	if !app.unavailOpen { // closed with Esc or a click beside it
		app.Unavailable, app.unavail = nil, nil
		return
	}
	p := app.pal
	detail := fmt.Sprintf("“%s”来自片源“%s”，这个片源已关闭。打开它就能接着看，观看记录都还在。", u.Title, u.Name)
	switch {
	case u.Broken && u.Local:
		detail = fmt.Sprintf("“%s”来自片源“%s”，这个片源没有加载成功。它是从本机装的，再从本机装一次就能接着看，观看记录都还在。", u.Title, u.Name)
	case u.Broken:
		detail = fmt.Sprintf("“%s”来自片源“%s”，这个片源没有加载成功。在“管理片源”里重新安装它就能接着看，观看记录都还在。", u.Title, u.Name)
	case !u.Installed && u.Repo != "":
		detail = fmt.Sprintf("“%s”来自片源“%s”，这个片源还没有安装。装上它就能接着看，观看记录都还在。", u.Title, u.Name)
	case !u.Installed:
		detail = fmt.Sprintf("“%s”来自片源“%s”，这个片源现在没有安装，暂时打不开。观看记录会一直保留。", u.Title, u.Name)
	}
	app.dialog(c, &app.unavailOpen, 400, "片源不可用", func(backdrop, panel ui.Element) {
		ui.Text(c, "片源不可用").FontSize(17).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(2)
		app.dialogText(c, detail)
		app.dialogActions(c, func() {
			app.dialogButton(c, pillSecondary, nil, "好").OnClick(func() { app.Unavailable = nil })
			if !u.Installed && u.Repo != "" {
				app.dialogButton(c, pillPrimary, nil, "安装"+u.Name).OnClick(func() {
					app.Unavailable = nil
					app.PrepareInstall(u.Repo)
				})
				return
			}
			app.dialogButton(c, pillPrimary, nil, "管理片源").OnClick(func() {
				app.Unavailable = nil
				app.CloseWatch()
				app.Go(core.PageSources)
			})
		}).Margin(8, 0, 0)
	})
}
