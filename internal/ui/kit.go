package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// palette holds the app's colors, for the light and the dark appearance.
// The surfaces step up from the canvas: bg, panel, surface, elevated.
type palette struct {
	dark       bool
	bg         ui.Color // the canvas: the content's background
	sidebar    ui.Color // under the sidebar where no material shows
	panel      ui.Color // sections, sheets, the player's side panel
	surface    ui.Color // cards, chips, cells
	elevated   ui.Color // the top of a dialog
	text       ui.Color
	muted      ui.Color
	faint      ui.Color
	hairline   ui.Color
	hover      ui.Color
	press      ui.Color
	accent     ui.Color
	accent2    ui.Color // the accent's partner in a gradient, as in the icon
	accentSoft ui.Color // fills tinted with the accent
	onAccent   ui.Color
	glow       ui.Color // the accent's glow under what it fills
	shade      ui.Color // the shadow under posters and panels
	scrim      ui.Color // over the window under a dialog
}

var (
	white = ui.RGB(255, 255, 255)
	black = ui.RGB(0, 0, 0)
)

func lightPalette() palette {
	accent := ui.Oklch(0.62, 0.22, 18)
	return palette{
		bg:         ui.Hex("#ffffff"),
		sidebar:    ui.Hex("#f5f5f7"),
		panel:      ui.Hex("#f6f7f9"),
		surface:    ui.Hex("#eff1f4"),
		elevated:   ui.Hex("#ffffff"),
		text:       ui.Hex("#1d1d1f"),
		muted:      ui.RGBA(60, 60, 67, 0.64),
		faint:      ui.RGBA(60, 60, 67, 0.32),
		hairline:   ui.RGBA(0, 0, 0, 0.08),
		hover:      ui.RGBA(0, 0, 0, 0.045),
		press:      ui.RGBA(0, 0, 0, 0.08),
		accent:     accent,
		accent2:    ui.Oklch(0.7, 0.18, 42),
		accentSoft: accent.Alpha(0.11),
		onAccent:   white,
		glow:       accent.Alpha(0.32),
		shade:      ui.RGBA(16, 18, 27, 0.18),
		scrim:      ui.RGBA(10, 11, 16, 0.38),
	}
}

func darkPalette() palette {
	accent := ui.Oklch(0.66, 0.21, 18)
	return palette{
		dark:       true,
		bg:         ui.Hex("#0c0d11"),
		sidebar:    ui.Hex("#101116"),
		panel:      ui.Hex("#14161c"),
		surface:    ui.Hex("#1b1e25"),
		elevated:   ui.Hex("#23262f"),
		text:       ui.Hex("#f3f4f7"),
		muted:      ui.RGBA(228, 231, 242, 0.6),
		faint:      ui.RGBA(228, 231, 242, 0.32),
		hairline:   ui.RGBA(255, 255, 255, 0.08),
		hover:      ui.RGBA(255, 255, 255, 0.06),
		press:      ui.RGBA(255, 255, 255, 0.1),
		accent:     accent,
		accent2:    ui.Oklch(0.72, 0.17, 42),
		accentSoft: accent.Alpha(0.16),
		onAccent:   white,
		glow:       accent.Alpha(0.4),
		shade:      ui.RGBA(0, 0, 0, 0.55),
		scrim:      ui.RGBA(0, 0, 0, 0.6),
	}
}

// contrasted is p for a desktop asking for more contrast (Increase Contrast):
// secondary text and lines stand out clearly on the background, and the
// accent fills flat, without the lighter partner its text sits less well on.
func (p palette) contrasted() palette {
	p.muted = p.text.Alpha(0.85)
	p.faint = p.text.Alpha(0.7)
	p.hairline = p.text.Alpha(0.35)
	p.accent2 = p.accent
	p.accentSoft = p.accent.Alpha(0.2)
	return p
}

// applyPalette makes p the theme's colors, so MyGo's own widgets (the
// search field, the slider, toasts) match the app.
func applyPalette(c *ui.Context, p palette) {
	t := *c.Theme()
	t.Dark = p.dark
	t.Background, t.Surface = p.bg, p.surface
	t.SurfaceHover, t.SurfacePressed = p.surface.Mix(p.text, 0.06), p.surface.Mix(p.text, 0.1)
	t.Text, t.TextMuted, t.Border = p.text, p.muted, p.hairline
	t.Accent, t.AccentText = p.accent, p.onAccent
	if p.dark {
		t.AccentHover, t.AccentPressed = p.accent.MixOklab(white, 0.15), p.accent.MixOklab(black, 0.15)
	} else {
		t.AccentHover, t.AccentPressed = p.accent.MixOklab(black, 0.1), p.accent.MixOklab(black, 0.2)
	}
	t.Selection = p.accent.Alpha(0.3)
	t.Focus = p.accent.Alpha(0.6)
	if c.Preferences().HighContrast {
		t.Focus = p.accent
	}
	t.Radius = 8
	c.SetTheme(&t)
}

var quick = ui.Animation{Duration: 120 * time.Millisecond}

// pressable gives b the hover fill and the press give of the app's buttons.
func pressable(b ui.Element, rest, hover ui.Color, give float32) ui.Element {
	bg := rest
	if b.Hovered() {
		bg = hover
	}
	b.Background(b.AnimateColor("bg", bg, quick))
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = give
	}
	return b.AnimatePose(pose, ui.Snappy)
}

// tooltip is Element.Tooltip for a tip that repeats the element's name,
// which Tooltip would have screen readers read a second time.
func tooltip(c *ui.Context, anchor ui.Element, s string) {
	t := c.Theme()
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.MaxWidth(t.Space(80)).Padding(5, 8).Radius(5).Background(t.Text).TextColor(t.Background).FontSize(t.FontSize-1).
			Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.2)).
			AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 6, 0)
		tip.Children(func() { ui.Text(c, s) })
	})
}

// fullTip shows s, the text of t, in full as a tip while an ellipsis cuts
// it (Truncated reads the previous frame). It uses tooltip rather than
// Element.Tooltip, which would set s as t's Description: screen readers,
// which read the whole text already, would read it all a second time.
func fullTip(c *ui.Context, t ui.Element, s string) ui.Element {
	if t.Truncated() {
		tooltip(c, t, s)
	}
	return t
}

// roundButton is a borderless round button, which a soft circle marks
// under the pointer and which gives a little as it is pressed. label may end in the key that
// presses it, as "返回 (Esc)": the tooltip shows the key, and screen readers
// read only the name, being told the key with KeyShortcuts.
func roundButton(c *ui.Context, size float32, color ui.Color, label string) ui.Element {
	name, _, _ := strings.Cut(label, " (")
	b := ui.ButtonBase(c).Size(size+16, size+16).Center().Radius(999).Label(name).TextColor(color)
	if label != "" {
		tooltip(c, b, label)
	}
	return pressable(b, ui.Transparent, ui.RGBA(128, 128, 128, 0.16), 0.88)
}

// hitSized makes b as big as a finger taps, on a touch screen.
func (app *App) hitSized(b ui.Element) ui.Element {
	if side := app.m().hit; side > 0 {
		b.Size(side, side)
	}
	return b
}

// iconButton is a roundButton showing a Lucide icon.
func iconButton(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string) ui.Element {
	b := roundButton(c, size, color, label)
	b.Children(func() { ui.Icon(c, icon).Size(size, size) })
	return b
}

// symbolButton is a roundButton showing an SF Symbol.
func symbolButton(c *ui.Context, symbol string, size float32, color ui.Color, label string) ui.Element {
	b := roundButton(c, size, color, label)
	b.Children(func() { sfIcon(c, symbol).Size(size).Color(color) })
	return b
}

// pillButton is a rounded button with an optional icon and a label.
func pillButton(c *ui.Context, icon *ui.SVG, label string, bg, fg ui.Color) ui.Element {
	return pillSized(c, pillSize, icon, label, bg, fg)
}

func pillSized(c *ui.Context, sz buttonSize, icon *ui.SVG, label string, bg, fg ui.Color) ui.Element {
	b := ui.ButtonBase(c).Height(sz.h).PaddingX(17).Gap(7).Radius(999).AlignItems(ui.Center).TextColor(fg)
	pressable(b, bg, bg.Mix(fg, 0.12), 0.96)
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(sz.text+0.5, sz.text+0.5)
		}
		ui.Text(c, label).FontSize(sz.text).FontWeight(600).SingleLine()
	})
	return b
}

// pillKind is what a pill button does: the main action, a quiet one, or
// one offered beside others.
type pillKind uint8

const (
	pillPrimary pillKind = iota
	pillSecondary
	pillTinted
)

// pill is a pill button of kind, sz big: primary is the accent pill, lit
// from the accent to its partner and glowing; secondary the quiet one;
// tinted the accent pill, light.
func (app *App) pill(c *ui.Context, sz buttonSize, kind pillKind, icon *ui.SVG, label string) ui.Element {
	p := app.pal
	switch kind {
	case pillSecondary:
		return pillSized(c, sz, icon, label, p.surface, p.text).Border(1, p.hairline)
	case pillTinted:
		return pillSized(c, sz, icon, label, p.accentSoft, p.accent)
	}
	b := pillSized(c, sz, icon, label, ui.Transparent, p.onAccent)
	lit := b.AnimateTo("lit", boolf(b.Hovered()), quick)
	return b.Gradient(p.accent.MixOklab(white, 0.12*lit), p.accent2.MixOklab(white, 0.12*lit), 90).
		Shadow(0, 4+2*lit, 14+6*lit, -4, p.glow)
}

// primary, secondary and tinted are the pills of each kind as a computer
// shows them, whatever the form; button is one sized for the form.
func (app *App) primary(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return app.pill(c, pillSize, pillPrimary, icon, label)
}

func (app *App) secondary(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return app.pill(c, pillSize, pillSecondary, icon, label)
}

func (app *App) tinted(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return app.pill(c, pillSize, pillTinted, icon, label)
}

func (app *App) button(c *ui.Context, kind pillKind, icon *ui.SVG, label string) ui.Element {
	return app.pill(c, app.m().button, kind, icon, label)
}

// clearButton is a pill of ink, see-through, over a picture: white over a
// video, the text's color over a backdrop that fades into the page.
func clearButton(c *ui.Context, icon *ui.SVG, label string, ink ui.Color) ui.Element {
	return pillButton(c, icon, label, ink.Alpha(0.12), ink).Border(1, ink.Alpha(0.22))
}

// chip is a small pill choosing one of several options, as a computer
// shows it, whatever the form.
func (app *App) chip(c *ui.Context, label string, selected bool) ui.Element {
	return app.chipSized(c, metricsOf[formDesktop].chip, label, selected)
}

// pageChip is chip sized for the form: taller for a finger, which taps a
// band of the row around the pill.
func (app *App) pageChip(c *ui.Context, label string, selected bool) ui.Element {
	return app.chipSized(c, app.m().chip, label, selected)
}

func (app *App) chipSized(c *ui.Context, sz chipSize, label string, selected bool) ui.Element {
	p := app.pal
	// The ring goes inside: chips sit at the edges of scrolling rows, which clip.
	b := ui.ButtonBase(c).Height(sz.hit).Center().FocusRingOffset(-2)
	rest, fg := p.surface, p.muted
	if selected {
		rest, fg = p.text, p.bg
	}
	text := func() {
		t := ui.Text(c, label).FontSize(sz.text).SingleLine().TextColor(b.AnimateColor("fg", fg, quick))
		if selected {
			t.FontWeight(600)
		}
	}
	if sz.hit <= sz.h {
		b.PaddingX(14).Radius(999)
		pressable(b, rest, rest.Mix(p.text, 0.08), 0.95)
		b.Children(text)
		return b
	}
	b.AnimatePose(ui.Pose{Scale: 1 - 0.05*boolf(b.Pressed())}, ui.Snappy)
	b.Children(func() {
		ui.Row(c).Height(sz.h).PaddingX(16).Radius(999).Center().Background(b.AnimateColor("bg", rest, quick)).Children(text)
	})
	return b
}

// dialog shows a dialog while *open, named label: a card w wide at most
// over the dimmed window, as dialogPanel draws it; on a phone, a sheet
// that comes up from the bottom of the screen, which a finger drags away.
// build styles the panel the dialog's content goes in, and fills it; it
// may read the backdrop's clicks. It returns DialogBase's panel.
func (app *App) dialog(c *ui.Context, open *bool, w float32, label string, build func(backdrop, panel ui.Element)) ui.Element {
	if app.form != formTabs {
		return ui.DialogBase(c, open, func(backdrop, panel ui.Element) {
			app.dialogPanel(c, backdrop, panel, w, label)
			build(backdrop, panel)
		})
	}
	return ui.DialogBase(c, open, func(backdrop, sheet ui.Element) {
		app.bottomSheet(c, open, backdrop, sheet, label, func(panel ui.Element) { build(backdrop, panel) })
	})
}

// sheetState is where a bottom sheet is: dragged down from its rest by
// offset; born in its first frame, below the screen, and up once sent up.
type sheetState struct {
	offset   ui.Point
	born, up bool
}

// bottomSheet makes sheet, a dialog's panel, a sheet along the bottom of
// the screen, as wide as it, its top corners round and a grabber at its
// top: it comes up from below the screen as it opens, and goes down again
// dragged down past a third of its height, or thrown, which closes it.
// fill styles and fills the panel inside it, clear of the home indicator.
func (app *App) bottomSheet(c *ui.Context, open *bool, backdrop, sheet ui.Element, label string, fill func(panel ui.Element)) {
	p := app.pal
	in := app.insets
	_, wh := c.Size()
	st := ui.Local(sheet, "sheet", func() sheetState { return sheetState{offset: ui.Point{Y: wh}, born: true} })
	h := sheet.LayoutBounds().H
	if h <= 0 {
		h = wh
	}
	// Its first frame puts it below the screen, the next sends it up
	// from there, before Draggable reads where it goes.
	if st.born {
		st.born = false
		c.AnimationFrame()
	} else if !st.up {
		st.up, st.offset = true, ui.Point{}
	}
	sheet.Draggable(&st.offset, ui.DraggableOptions{
		Axis:   ui.Vertical,
		Bounds: &ui.Rect{H: wh},
		Snap: func(at ui.Point) ui.Point {
			if at.Y > h/3 {
				return ui.Point{Y: wh}
			}
			return ui.Point{}
		},
	})
	r := app.m().dialogRadius
	backdrop.Justify(ui.End).AlignItems(ui.Stretch)
	sheet.MaxHeight(wh-in.top-8).Radius(r, r, 0, 0).Gradient(p.elevated, p.panel, 180).Padding(0, in.right, in.bottom, in.left).
		Shadow(0, -2, 24, 0, p.shade.Alpha(0.6)).Label(label)
	if p.dark {
		sheet.InsetShadow(0, 1, 0, 0, white.Alpha(0.06))
	}
	ui.Box(c.Key("grabber")).Absolute().Top(6).Left(0).Right(0).Height(5).Center().AccessHidden(true).Children(func() {
		ui.Box(c).Size(36, 5).Radius(2.5).Background(p.text.Alpha(0.2))
	})
	panel := ui.Column(c.Key("panel")).Padding(28, 24, 16).Gap(12).Shrink(1).MinHeight(0)
	panel.Children(func() { fill(panel) })
	if st.up && st.offset.Y >= wh-0.5 && !sheet.Dragging() && sheet.DragOffset().Y >= wh-1 {
		*open = false // dragged away, and gone
	}
	// The scrim follows it, so the view is built while it moves.
	if sheet.Transitioning() {
		c.AnimationFrame()
	}
	backdrop.Background(p.scrim.Alpha(min(max(1-sheet.DragOffset().Y/h, 0), 1)))
}

// dialogActions is the row of a dialog's buttons, dialogButton's: at its
// end, or across a phone's sheet, the buttons sharing its width.
func (app *App) dialogActions(c *ui.Context, buttons func()) ui.Element {
	if app.form == formTabs {
		return ui.Row(c).Gap(10).Children(buttons)
	}
	return ui.Row(c).Gap(10).Justify(ui.End).Children(buttons)
}

// dialogButton is a button of a dialog's row of them, of kind.
func (app *App) dialogButton(c *ui.Context, kind pillKind, icon *ui.SVG, label string) ui.Element {
	if app.form == formTabs {
		b := app.pill(c, sheetButton, kind, icon, label).Grow(1).Basis(0).Justify(ui.Center)
		if kind != pillSecondary {
			b.Border(1, ui.Transparent) // as wide as the secondary's
		}
		return b
	}
	return app.button(c, kind, icon, label)
}

// dialogPanel gives a dialog's panel the app's look, w wide at most: a
// sheet lit from above, its rim drawn, over a dimmed window.
func (app *App) dialogPanel(c *ui.Context, backdrop, panel ui.Element, w float32, label string) {
	p := app.pal
	ww, _ := c.Size()
	backdrop.Background(p.scrim)
	panel.Width(min(w, ww-24)).Radius(app.m().dialogRadius).Gradient(p.elevated, p.panel, 180).Border(1, p.hairline).
		Padding(24).Gap(12).Shadow(0, 24, 64, -8, p.shade.Alpha(1.6)).Shadow(0, 2, 6, 0, p.shade.Alpha(0.5)).Label(label)
	if p.dark {
		panel.InsetShadow(0, 1, 0, 0, white.Alpha(0.06))
	}
}

// sheet gives el, a card that holds controls, the look of a raised panel:
// lit from above, its rim drawn, and in the light a soft shadow.
func (app *App) sheet(el ui.Element) ui.Element {
	p := app.pal
	el.Gradient(ternary(p.dark, p.surface, p.elevated), p.panel, 180).Border(1, p.hairline)
	if p.dark {
		return el.InsetShadow(0, 1, 0, 0, white.Alpha(0.05))
	}
	return el.Shadow(0, 8, 24, -12, p.shade).Shadow(0, 1, 2, 0, p.shade.Alpha(0.35))
}

// dialogText is a dialog's explanation under its title.
func (app *App) dialogText(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(13.5).LineHeight(1.5).TextColor(app.pal.muted)
}

// tag is a small label in the accent, beside what it marks.
func (app *App) tag(c *ui.Context, text string) ui.Element {
	p := app.pal
	return ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(p.accent).Padding(1, 6).Radius(5).Background(p.accentSoft).SingleLine()
}

// eyebrow is a small label in the accent over a title, set off by a dash
// before it: what the title belongs to. It returns the label.
func (app *App) eyebrow(c *ui.Context, text string) ui.Element {
	p := app.pal
	var t ui.Element
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(18, 2).Radius(1).Gradient(p.accent, p.accent2, 90)
		t = ui.Text(c, text).FontSize(11.5).FontWeight(700).LetterSpacing(1.5).TextColor(p.accent).SingleLine()
	})
	return t
}

// sectionHead is the heading of a section of a page, with a note beside
// it and, at its end, a quiet action, as "全部记录 ›"; it returns the row.
func (app *App) sectionHead(c *ui.Context, title, note, action string, onAction func()) ui.Element {
	p := app.pal
	row := ui.Row(c).Gap(10).AlignItems(ui.Center).MinHeight(30)
	row.Children(func() {
		ui.Text(c, title).FontSize(19).FontWeight(700).TextColor(p.text).Shrink(0).Role(ui.RoleHeading).Level(2)
		if note != "" {
			ui.Text(c, note).FontSize(12.5).TextColor(p.muted).SingleLine().Shrink(1).Margin(3, 0, 0)
		}
		ui.Spacer(c)
		if onAction == nil {
			return
		}
		b := ui.ButtonBase(c.Key("action")).Height(max(28, app.m().hit)).PaddingX(8).Gap(1).Radius(8).AlignItems(ui.Center).Margin(0, -8, 0, 0).Label(action)
		pressable(b, ui.Transparent, p.hover, 0.96)
		fg := b.AnimateColor("fg", ternary(b.Hovered(), p.accent, p.muted), quick)
		b.Children(func() {
			ui.Text(c, action).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
			ui.Icon(c, iconChevronRight).Size(13, 13).TextColor(fg)
		})
		b.OnClick(onAction)
	})
	return row
}

// fact is a small quiet tag, a fact about what it is beside, which reads
// on a surface as well as over a picture.
func (app *App) fact(c *ui.Context, text string) ui.Element {
	p := app.pal
	return ui.Text(c, text).FontSize(11.5).FontWeight(500).TextColor(p.muted).Padding(2, 8).Radius(6).
		Background(p.text.Alpha(0.06)).Border(1, p.hairline).SingleLine()
}

// radio makes b one of a group's choices for assistive technology, inside
// a choices row.
func radio(b ui.Element, on bool) ui.Element { return b.Role(ui.RoleRadio).Checked(on) }

// choices is a row of radio buttons, one stop of Tab, the arrows moving
// among them.
func choices(c *ui.Context, label string) ui.Element {
	return ui.Row(c).Role(ui.RoleRadioGroup).Label(label).FocusGroup(ui.Horizontal)
}

// tab is a text tab with an accent bar under the chosen one.
func (app *App) tab(c *ui.Context, label string, selected bool) ui.Element {
	p := app.pal
	b := ui.ButtonBase(c).PaddingY(4).Role(ui.RoleTab).Label(label).AccessSelected(selected)
	on := b.AnimateTo("on", boolf(selected), ui.Smooth)
	color := p.muted
	if selected || b.Hovered() {
		color = p.text
	}
	b.Children(func() {
		ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(15).FontWeight(600).TextColor(b.AnimateColor("fg", color, quick)).SingleLine()
			ui.Box(c).Height(3).Width(18 * on).Radius(2).Background(p.accent).Opacity(on)
		})
	})
	return b
}

// ---- Skeletons ----

// shimmer is how the blocks of a skeleton look: gray blocks with a lighter
// band sweeping across them, in step across the window.
type shimmer struct {
	base, sheen ui.Color
	span        float32
	still       bool
}

const (
	shimmerPeriod = 1600 * time.Millisecond
	shimmerSweep  = 1100 * time.Millisecond
	shimmerBand   = 260
)

func (app *App) shimmer(c *ui.Context) shimmer {
	s := shimmer{base: app.pal.surface, sheen: app.pal.elevated}
	s.span, _ = c.Size()
	s.still = c.Preferences().ReduceMotion
	return s
}

func (s shimmer) paint(p *ui.Painter, r ui.Rect, radius float32) {
	if s.still || r.W <= 0 {
		p.Fill(r, s.base, radius)
		return
	}
	at := time.Duration(p.Now().UnixNano() % int64(shimmerPeriod))
	if at >= shimmerSweep {
		p.Fill(r, s.base, radius)
		p.After(shimmerPeriod - at)
		return
	}
	p.AnimationFrameRate(60)
	t := float32(at) / float32(shimmerSweep)
	x := -shimmerBand/2 + t*(s.span+shimmerBand)
	if x+shimmerBand/2 < r.X || x-shimmerBand/2 > r.X+r.W {
		p.Fill(r, s.base, radius)
		return
	}
	along := func(x float32) float32 { return (x - r.X) / r.W }
	p.FillGradient(r, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: s.base, At: along(x - shimmerBand/2)},
		{Color: s.sheen, At: along(x)},
		{Color: s.base, At: along(x + shimmerBand/2)},
	}}, radius)
}

// bone is a block of the skeleton, as big as it is laid out.
func (s shimmer) bone(c *ui.Context, radius float32) ui.Element {
	return ui.Box(c).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) { s.paint(p, r, radius) })
}

// ---- Artwork ----

var artFade = ui.Animation{Duration: 320 * time.Millisecond}

// artIn returns how far bmp has faded in on el: over a moment once it
// loads while el shows, and at once if it was ready as el first showed.
func artIn(el ui.Element, bmp *ui.Bitmap) float32 {
	if bmp == nil {
		return el.Jump("art", 0)
	}
	return el.AnimateTo("art", 1, artFade)
}

func boolf(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// scrollOf is the scroll state of a list, which the list keeps for the view.
func scrollOf(f *Feed) *ui.ScrollState {
	if s, ok := f.UI.(*ui.ScrollState); ok {
		return s
	}
	s := &ui.ScrollState{}
	f.UI = s
	return s
}

func itoa(n int) string { return strconv.Itoa(n) }

// joinNonEmpty joins what there is of parts, as one line to read.
func joinNonEmpty(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), "，")
}

func ternary[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}

// pointerAt is where the pointer is over el.
func pointerAt(el ui.Element) (x, y float32) {
	x, y, _ = el.PointerPosition()
	return x, y
}
