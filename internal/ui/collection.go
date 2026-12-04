package ui

import (
	"fmt"
	"slices"
	"strings"

	core "github.com/giuem/ichiwa/internal/app"

	"github.com/egoist/mygo/ui"

	"github.com/giuem/ichiwa/internal/source"
)

// The collection page (docs/plugin-design.md §14): every page of a
// source's navigation, an actor's page, a ranking, a filter page. It
// draws what the source returns: an optional header, the filter rows,
// the sections and the cards, page by page.

func (app *App) collectionPage(c *ui.Context, cs *Collection, opened bool) {
	p := app.pal
	r := &cs.Results
	app.Ensure(cs)
	retry := func() { r.Err = ""; app.LoadMore(r) }
	portrait := opened && (cs.Header != nil && cs.Header.Image != "" || cs.Card != nil && cs.Card.Image != "")
	title, subtitle := cs.PageTitle(), ""
	var lead, tools func()
	if opened {
		c.OnShortcut(0, ui.KeyEscape, app.CloseCollection)
		c.OnShortcut(0, ui.KeyBack, app.CloseCollection)
		lead = func() { iconButton(c, iconChevronLeft, 18, p.muted, "返回").OnClick(app.CloseCollection) }
	} else {
		if cs.Header != nil {
			subtitle = cs.Header.Description
		}
		tools = func() {
			if !cs.Ranked() && len(cs.Chosen) > 0 {
				app.secondary(c, nil, "重置").OnClick(cs.Clear)
			}
			if iconButton(c, iconRefresh, 16, p.muted, "刷新").Clicked() {
				cs.Refresh()
			}
		}
	}
	if len(r.Items) == 0 && cs.First == nil && !portrait {
		app.pageHeader(c, title, subtitle, lead, tools)
		switch {
		case r.Err != "" && r.Code == source.ErrSetup && app.Src != nil:
			app.setupNeeded(c, "片源的设置需要修改", r.ErrText())
		case r.Err != "" && app.signInFixes(r.Code):
			app.signInNeeded(c, app.Src, "需要先登录", r.ErrText())
		case r.Err != "":
			app.centered(c, iconX, "加载失败", r.ErrText(), retry)
		default:
			app.skeletonGrid(c, 3)
		}
		return
	}
	n, _ := columns(app.contentWidth(c))
	app.scrollPage(c, "col-"+cs.ID, scrollOf(r), title, lead, tools, func() {
		feature := ternary(opened, nil, app.featured(cs))
		switch {
		case portrait:
			app.portraitHeader(c, cs, retry)
		case feature != nil:
			app.hero(c, title, *feature)
		default:
			app.largeTitle(c, title, subtitle)
		}
		if h := cs.Header; h != nil && !portrait {
			facts := *h
			if !opened && feature == nil {
				facts.Description = "" // the subtitle
			}
			if len(facts.Meta) > 0 || facts.Description != "" {
				ui.Column(c).Gap(8).Margin(0, 0, 16).Children(func() { app.headerFacts(c, &facts) })
			}
		}
		resumed := !opened && app.resumeShelf(c, cs, n)
		app.filterRows(c, cs)
		if f := cs.First; f != nil {
			for i, sec := range f.Sections {
				app.section(c.Key(fmt.Sprint("sec", i)), cs, i, sec, n)
			}
		}
		switch {
		case len(r.Items) > 0:
			if resumed || cs.First != nil && len(cs.First.Sections) > 0 {
				ui.Text(c, "全部").FontSize(17).Bold().TextColor(p.text).Margin(8, 0, 14).Role(ui.RoleHeading).Level(2)
			} else if portrait {
				ui.Text(c, "作品").FontSize(17).Bold().TextColor(p.text).Margin(30, 0, 16).Role(ui.RoleHeading).Level(2)
			}
			layout := source.LayoutGrid
			if cs.First != nil {
				layout = cs.First.Layout
			}
			app.cards(c, gridIn{scrollOf(r), "results"}, core.Visible(r, n), layout)
			app.feedFooter(c, r.Loading, r.ErrText(), r.Code, r.More, retry)
		case r.Err != "":
			if !portrait || cs.First != nil {
				app.feedFooter(c, false, r.ErrText(), r.Code, true, retry)
			}
		case r.Loading || !r.Loaded:
			app.feedFooter(c, true, "", "", true, retry)
		case len(cs.Rows) > 0 && !cs.Ranked():
			ui.Text(c, "没有符合条件的内容，换个条件试试").FontSize(13).TextColor(p.muted).Padding(40, 0).AlignSelf(ui.Center)
		case cs.First == nil || len(cs.First.Sections) == 0:
			ui.Text(c, "这里还没有内容").FontSize(13).TextColor(p.muted).Padding(40, 0).AlignSelf(ui.Center)
		}
	})
	app.pump(c, r)
}

// resumeShelf leads a source's first page with a row of its dramas begun
// and not finished, latest first, to go on with in one click. It reports
// whether it showed.
func (app *App) resumeShelf(c *ui.Context, cs *Collection, n int) bool {
	if !app.firstPage(cs) {
		return false
	}
	id := app.SourceID()
	var recs []*Record
	for _, w := range app.Lib.Recent() {
		if w.Source == id && !w.Done() {
			recs = append(recs, w)
			if len(recs) == n {
				break
			}
		}
	}
	if len(recs) == 0 {
		return false
	}
	cards := make([]Card, len(recs))
	for i, w := range recs {
		cards[i] = w.Card
	}
	p := app.pal
	ui.Column(c.Key("resume")).Margin(0, 0, 18).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Margin(0, 0, 12).Children(func() {
			ui.Text(c, "继续观看").FontSize(17).Bold().TextColor(p.text).Grow(1).Role(ui.RoleHeading).Level(2)
			app.secondary(c, nil, "全部记录").OnClick(func() { app.Go(core.PageHistory) })
		})
		app.grid(c, gridIn{scrollOf(&cs.Results), "resume"}, cards, func(i int, _ Card) cardExtras {
			return app.recordExtras(c, recs[i])
		})
	})
	return true
}

// firstPage tells cs is a source's first page, unfiltered: the page it
// opens on, which a hero and the dramas to go on with lead.
func (app *App) firstPage(cs *Collection) bool {
	return len(app.Nav) > 0 && cs.ID == app.Nav[0].ID && len(cs.Rows) == 0
}

// featured is the card a source's first page features in its hero: the
// first of its first section, or of its list; nil on any other page, or
// for a person, round.
func (app *App) featured(cs *Collection) *Card {
	if !app.firstPage(cs) {
		return nil
	}
	var s Card
	switch {
	case cs.First != nil && len(cs.First.Sections) > 0 && len(cs.First.Sections[0].Items) > 0:
		s = cs.First.Sections[0].Items[0]
	case len(cs.Results.Items) > 0:
		s = cs.Results.Items[0]
	default:
		return nil
	}
	if s.Shape == source.ShapeCircle {
		return nil
	}
	return &s
}

// hero leads a source's first page with the card s, over its cover
// blurred and melting into the page: the page's title above it, what it
// says, and buttons to play it and to follow it. It runs under the
// page's bar, to the content's edges.
func (app *App) hero(c *ui.Context, title string, s Card) {
	p := app.pal
	_, wh := c.Size()
	bh := barHeight(c)
	height := min(440, max(340, 0.55*wh))
	wide := app.contentWidth(c) >= 560
	src := app.SourceID()
	bmp := app.posters.Get(src, s.Image)
	media := s.Kind != source.CardCollection
	ui.Box(c.Key("hero")).Height(height).Margin(-bh, -pagePad, 26).Children(func() {
		back := ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Clip().Gradient(p.accentSoft, p.bg, 160)
		in := artIn(back, bmp)
		back.Children(func() {
			if bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).ObjectPosition(0.5, 0.3).
					Scale(1.25, 1.25).Blur(40).Opacity(in)
			}
			// The backdrop melts into the page: under the text at the
			// start, and along the bottom.
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).LinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{Color: p.bg.Alpha(0.7), At: 0}, {Color: p.bg.Alpha(0.4), At: 0.5}, {Color: p.bg.Alpha(0.1), At: 1},
			}})
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).LinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: p.bg.Alpha(0.45), At: 0}, {Color: p.bg.Alpha(0), At: 0.3}, {Color: p.bg.Alpha(0.3), At: 0.6},
				{Color: p.bg.Alpha(0.65), At: 0.76}, {Color: p.bg.Alpha(0.9), At: 0.9}, {Color: p.bg, At: 1},
			}})
		})
		ui.Row(c).Absolute().Top(bh + 6).Left(pagePad).Right(pagePad).Bottom(30).Gap(30).AlignItems(ui.End).Children(func() {
			if wide {
				app.poster(c, src, s.Image, s.Title, 14).Width((height-bh-36)*cover).Shrink(0).
					Shadow(0, 24, 50, -12, p.shade.Alpha(1.5)).Shadow(0, 10, 36, -14, p.glow)
			}
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(10).Padding(0, 0, 4).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(18, 2).Radius(1).Gradient(p.accent, p.accent2, 90)
					ui.Text(c, title).FontSize(11.5).FontWeight(700).LetterSpacing(2.5).TextColor(p.accent).SingleLine().
						Role(ui.RoleHeading).Level(1)
				})
				fullTip(c, ui.Text(c, s.Title).FontSize(ternary[float32](wide, 32, 24)).FontWeight(800).LineHeight(1.22).
					MaxLines(2).TextColor(p.text).MaxWidth(640), s.Title)
				if len(s.Badges) > 0 || s.Note != "" {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
						for i, b := range s.Badges {
							app.fact(c.Key(i), b)
						}
						if s.Note != "" {
							ui.Text(c, s.Note).FontSize(12.5).TextColor(p.muted).SingleLine()
						}
					})
				}
				if s.Subtitle != "" {
					ui.Text(c, s.Subtitle).FontSize(13.5).LineHeight(1.6).TextColor(p.muted).MaxLines(ternary(wide, 3, 2)).MaxWidth(600)
				}
				ui.Row(c).Gap(10).Margin(8, 0, 0).Wrap().Children(func() {
					app.primary(c.Key("play"), ternary(media, iconPlayFill, nil), ternary(media, "立即播放", "打开")).
						Description(s.Title).OnClick(func() { app.openCard(src, s) })
					if !media {
						return
					}
					following := app.Lib.Following(source.Ref{Source: src, ID: s.ID})
					icon, label := ternary(following, iconCheck, iconPlus), ternary(following, "已追剧", "追剧")
					// Glass in the dark, frost in the light.
					var follow ui.Element
					if p.dark {
						follow = clearButton(c.Key("follow"), icon, label, p.text)
					} else {
						follow = pillButton(c.Key("follow"), icon, label, white.Alpha(0.65), p.text).Border(1, p.hairline)
					}
					follow.Description(s.Title).OnClick(func() { app.ToggleFollow(src, s) })
				})
			})
		})
	})
}

// cards draws the cards of a list as its layout says: a grid of covers,
// a ranking, or a list of rows. People, round, go in rows of their own.
func (app *App) cards(c *ui.Context, in gridIn, items []Card, layout source.Layout) {
	if len(items) == 0 {
		return
	}
	if people(items) {
		app.actorGrid(c, items, layout == source.LayoutRanked)
		return
	}
	switch layout {
	case source.LayoutRanked:
		app.grid(c, in, items, app.rankExtras(c))
	case source.LayoutList:
		app.cardList(c, items)
	default:
		app.grid(c, in, items, episodesExtras)
	}
}

// people tells the cards are all round collections, as people are, to
// draw in rows of their own.
func people(items []Card) bool {
	return !slices.ContainsFunc(items, func(a Card) bool {
		return a.Shape != source.ShapeCircle || a.Kind != source.CardCollection
	})
}

// rankExtras puts a card's place under its title, the first three in
// the accent.
func (app *App) rankExtras(c *ui.Context) func(i int, s Card) cardExtras {
	p := app.pal
	return func(i int, s Card) cardExtras {
		return cardExtras{badge: cardBadge(s), under: func() string {
			ui.Row(c).Gap(6).Children(func() {
				n := ui.Text(c, "TOP "+itoa(i+1)).FontSize(11).FixedLineHeight(noteLine).Bold()
				if i < 3 {
					n.TextColor(p.accent)
				} else {
					n.TextColor(p.muted)
				}
				if s.Note != "" {
					ui.Text(c, s.Note).FontSize(11).FixedLineHeight(noteLine).TextColor(p.muted).SingleLine()
				}
			})
			return joinNonEmpty(fmt.Sprintf("第%d名", i+1), s.Note)
		}, shape: shapeRank}
	}
}

// cardList draws cards as rows: a small cover beside the title.
func (app *App) cardList(c *ui.Context, items []Card) {
	p := app.pal
	ui.Column(c).Gap(4).Children(func() {
		for _, s := range items {
			badge := cardBadge(s)
			row := ui.ButtonBase(c.Key("row-" + s.ID)).Gap(12).Padding(6).Radius(10).AlignItems(ui.Start).Label(s.Title).
				Description(joinNonEmpty(badge, s.Subtitle, s.Note))
			pressable(row, ui.Transparent, p.hover, 0.98)
			row.Children(func() {
				app.poster(c, app.SourceID(), s.Image, s.Title, 7).Width(56).Shrink(0)
				ui.Column(c).Grow(1).Gap(4).Padding(2, 0).Children(func() {
					fullTip(c, ui.Text(c, s.Title).FontSize(13.5).FontWeight(600).MaxLines(2).TextColor(p.text), s.Title)
					if line := joinNonEmpty(badge, s.Note); line != "" {
						ui.Text(c, line).FontSize(11.5).TextColor(p.muted)
					}
					if s.Subtitle != "" {
						ui.Text(c, s.Subtitle).FontSize(11.5).TextColor(p.faint).MaxLines(2)
					}
				})
			})
			if row.Clicked() {
				app.openCard(app.SourceID(), s)
			}
		}
	})
}

// filterRows draws the filter rows. A ranking's first row is its tabs, and
// the rest rows of chips; any other page's rows are a filter panel, under
// which a line sets the cards apart.
func (app *App) filterRows(c *ui.Context, cs *Collection) {
	p := app.pal
	if len(cs.Rows) == 0 {
		return
	}
	value := func(row FilterRow) string {
		if v, ok := cs.Chosen[row.Key]; ok {
			return v
		}
		return row.Value
	}
	if cs.Ranked() {
		ui.Column(c).Padding(0, 0, 18).Gap(14).Children(func() {
			row0 := cs.Rows[0]
			cur0 := value(row0)
			ui.Row(c).Gap(22).Role(ui.RoleTabList).Label(row0.Title).FocusGroup(ui.Horizontal).Children(func() {
				for _, opt := range row0.Options {
					selected := opt.Value == cur0
					if app.tab(c.Key("tab-"+opt.Value), opt.Title, selected).Clicked() && !selected {
						cs.Choose(row0.Key, opt.Value)
					}
				}
			})
			for _, row := range cs.Rows[1:] {
				if len(row.Options) == 0 {
					continue
				}
				cur := value(row)
				choices(c.Key("row-"+row.Key), row.Title).Gap(8).Wrap().Children(func() {
					for _, opt := range row.Options {
						selected := opt.Value == cur
						if radio(app.chip(c.Key(opt.Value), opt.Title, selected), selected).Clicked() && !selected {
							cs.Choose(row.Key, opt.Value)
						}
					}
				})
			}
		})
		return
	}
	// A row whose "all" says which row it is needs no title beside it.
	titled := slices.ContainsFunc(cs.Rows, func(row FilterRow) bool {
		return len(row.Options) == 0 || row.Options[0].Value != "" || row.Options[0].Title == "全部"
	})
	ui.Column(c).Gap(6).Children(func() {
		for _, row := range cs.Rows {
			line := choices(c.Key("row-"+row.Key), row.Title).Gap(4).AlignItems(ui.Start)
			// A row of more options than a line takes shows one line of
			// them until opened, or while its choice or the focus is below.
			open := ui.Local(line, "open", func() bool { return false })
			line.Children(func() {
				key := row.Key
				if titled {
					ui.Row(c).Width(56).Height(optionHeight).AlignItems(ui.Center).Shrink(0).Children(func() {
						ui.Text(c, row.Title).FontSize(12.5).FontWeight(600).TextColor(p.muted).SingleLine()
					})
				}
				cur := value(row)
				below := false
				clip := ui.Column(c).Grow(1).Shrink(1)
				var wrap ui.Element
				clip.Children(func() {
					wrap = ui.Row(c).Gap(4).Wrap()
					wrap.Children(func() {
						top := float32(0)
						for i, o := range row.Options {
							value := o.Value
							optKey := value
							if optKey == "" {
								optKey = "all"
							}
							el := app.option(c.Key(optKey), o.Title, cur == value)
							if value == "" && !strings.HasPrefix(o.Title, "全部") {
								el.Label("全部" + o.Title)
							}
							el.OnClick(func() { cs.Choose(key, value) })
							b := el.LayoutBounds() // the last frame's
							if i == 0 {
								top = b.Y
							} else if cur == value && b.H > 0 && b.Y > top+optionHeight/2 {
								below = true
							}
						}
					})
				})
				tall := wrap.LayoutBounds().H > optionHeight+1
				if !tall {
					return
				}
				held := below || wrap.FocusWithin()
				if !*open && !held {
					clip.Height(optionHeight).ClipY()
				}
				if held {
					return
				}
				t := ui.ButtonBase(c.Key("more")).Height(optionHeight).PaddingX(9).Gap(3).Radius(7).AlignItems(ui.Center).Shrink(0).
					Label(ternary(*open, "收起", "更多") + row.Title).Expanded(*open)
				pressable(t, ui.Transparent, p.hover, 0.95)
				t.Children(func() {
					ui.Text(c, ternary(*open, "收起", "更多")).FontSize(12.5).TextColor(p.muted).SingleLine()
					ui.Icon(c, iconChevronDown).Size(13, 13).TextColor(p.muted).Rotate(t.AnimateTo("turn", boolf(*open)*180, ui.Smooth))
				})
				if t.Clicked() {
					*open = !*open
				}
			})
		}
	})
	ui.Box(c).Height(1).Background(p.hairline).Margin(14, 0, 22)
}

// portraitHeader is the header of a page about someone or something with
// a picture: the picture, the name, and what the header says.
func (app *App) portraitHeader(c *ui.Context, cs *Collection, retry func()) {
	p := app.pal
	name := cs.PageTitle()
	image, shape := "", source.ShapeCircle
	if cs.Card != nil {
		image = cs.Card.Image
		if cs.Card.Shape != "" {
			shape = cs.Card.Shape
		}
	}
	if h := cs.Header; h != nil {
		if h.Image != "" {
			image = h.Image
		}
		if h.Shape != "" {
			shape = h.Shape
		}
	}
	ui.Row(c).Gap(22).AlignItems(ui.Center).Children(func() {
		if shape == source.ShapeCircle {
			app.avatar(c, app.SourceID(), image, name, 96)
		} else {
			app.poster(c, app.SourceID(), image, name, 10).Width(96).Shrink(0)
		}
		ui.Column(c).Grow(1).Shrink(1).Gap(8).Children(func() {
			ui.Text(c, name).FontSize(28).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(1)
			r := &cs.Results
			switch info := cs.Header; {
			case info == nil && cs.First == nil && r.Err != "":
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, r.ErrText()).FontSize(12.5).TextColor(p.muted).Role(ui.RoleAlert)
					app.retryButton(c, r.Code, retry)
				})
			case info == nil && cs.First == nil:
				ui.Box(c).Role(ui.RoleStatus).Label("加载中")
				sh := app.shimmer(c)
				sh.bone(c, 4).Height(12).Width(180)
				sh.bone(c, 4).Height(12).Width(320)
			case info != nil:
				app.headerFacts(c, info)
			}
		})
	})
}

// headerFacts shows what a header says under its title.
func (app *App) headerFacts(c *ui.Context, info *source.Header) {
	p := app.pal
	if len(info.Meta) > 0 {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			for i, m := range info.Meta {
				if m.Label == "" {
					ui.Text(c.Key(i), m.Value).FontSize(11.5).FontWeight(500).TextColor(p.muted).Padding(2, 8).Radius(6).Background(p.surface)
				} else {
					ui.Text(c.Key(i), m.Value+" "+m.Label).FontSize(12.5).TextColor(p.muted)
				}
			}
		})
	}
	if info.Description != "" {
		ui.Text(c, info.Description).FontSize(13).TextColor(p.muted).MaxLines(3).MaxWidth(680)
	}
}

// section draws a section of a collection page: its cards, given or
// loaded from its collection, in one row, a grid or a ranking.
func (app *App) section(c *ui.Context, cs *Collection, i int, sec Section, n int) {
	p := app.pal
	items := sec.Items
	var f *Feed
	if len(items) == 0 && sec.Collection != "" {
		f = app.ColSection(cs, sec.Collection)
		items = f.Items
	}
	ui.Column(c).Margin(0, 0, 18).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Margin(0, 0, 12).Children(func() {
			ui.Text(c, sec.Title).FontSize(17).Bold().TextColor(p.text).Grow(1).Role(ui.RoleHeading).Level(2)
			if sec.More != "" {
				more := sec
				app.secondary(c, nil, "查看全部").OnClick(func() {
					app.OpenCollection(Card{Kind: source.CardCollection, ID: more.More, Title: more.Title})
				})
			}
		})
		switch {
		case len(items) > 0:
			shown := items
			if sec.Layout != source.SectionGrid && len(shown) > n {
				shown = shown[:n]
			}
			layout := source.LayoutGrid
			if sec.Layout == source.SectionRanked {
				layout = source.LayoutRanked
			}
			app.cards(c, gridIn{scrollOf(&cs.Results), fmt.Sprint("section", i)}, shown, layout)
		case f != nil && f.Err != "":
			app.feedFooter(c, false, f.ErrText(), f.Code, true, func() { f.Err = ""; f.More = true; app.LoadMore(f) })
		case f != nil && f.Loading:
			app.feedFooter(c, true, "", "", true, nil)
		}
	})
}
