package ui

import "runtime"

// form is how the window lays the app out, chosen each frame from the
// device and the window's width: an iPhone Duo folds from one to the
// other, and an iPad in Split View or Slide Over can be as narrow as a
// phone.
type form uint8

const (
	// formDesktop is a computer's: a pointer, the sidebar, a title bar.
	formDesktop form = iota
	// formSplit is a wide touch screen's, as an iPad or an unfolded
	// iPhone Duo: the sidebar, with sizes for fingers.
	formSplit
	// formTabs is a narrow touch screen's, as an iPhone or a folded Duo:
	// a bar of tabs along the bottom and pages pushed on a stack.
	formTabs
)

// touchOS tells the app runs on a phone or a tablet, where fingers, not
// a pointer, act on it.
var touchOS = runtime.GOOS == "ios" || runtime.GOOS == "android"

// tabsMaxWidth is the widest window, in DIPs, that takes the tabs: an
// iPad's narrowest Split View is narrower, and an iPhone held on its side
// is wider and takes the sidebar, as Mail does.
const tabsMaxWidth = 700

// formFor is the form of a window width wide.
func formFor(touch bool, width float32) form {
	switch {
	case !touch:
		return formDesktop
	case width < tabsMaxWidth:
		return formTabs
	}
	return formSplit
}

// touch tells the form is for fingers.
func (f form) touch() bool { return f != formDesktop }

// metrics are the sizes a form lays the app out with, in DIPs.
type metrics struct {
	// sidebar is the sidebar's width, 0 for none: the tabs take its place.
	sidebar float32
	// navRow is the height of a row of the sidebar, navText its label's
	// size and navIcon its icon's.
	navRow, navText, navIcon float32
	// pagePad is the room at a page's sides, scrollbar what its scroll bar
	// takes beside the content: none where it shows over it.
	pagePad, scrollbar float32
	// cardMinW is how narrow a card of a grid gets, cardGap the room
	// between cards side by side and rowGap between their rows.
	cardMinW, cardGap, rowGap float32
	// actorMinW is how narrow a person's card gets, pluginMinW a plugin's.
	actorMinW, pluginMinW float32
	// barMin is the least height of the bar along a page's top, barPad
	// what it adds to the window's title bar, and barText its title's size.
	barMin, barPad, barText float32
	// title is the size of a page's large title, titleWeight its weight.
	title       float32
	titleWeight int
	// option is the height of an option of a filter row.
	option float32
	// hit is the least side of what a finger taps, 0 with a pointer.
	hit float32
	// button is the size of a button of a dialog or a page.
	button buttonSize
	// chip is the size of a chip.
	chip chipSize
	// dialogRadius is the corner of a dialog's card.
	dialogRadius float32
}

// buttonSize is how big a pill button is: its height and its label's size.
type buttonSize struct{ h, text float32 }

// chipSize is how big a chip is: the pill's height, what a finger taps of
// it, at least as tall, and its label's size.
type chipSize struct{ h, hit, text float32 }

// pillSize is the pill buttons' size with a pointer, and sheetButton a
// phone's sheet's, which share its width.
var (
	pillSize    = buttonSize{36, 13.5}
	sheetButton = buttonSize{50, 17}
)

// metricsOf are the forms' metrics. The desktop's sidebar and pages keep
// the sizes they had before the touch forms came.
var metricsOf = [...]metrics{
	formDesktop: {
		sidebar: 220, navRow: 34, navText: 13.5, navIcon: 17,
		pagePad: 32, scrollbar: 12,
		cardMinW: 156, cardGap: 20, rowGap: 28,
		actorMinW: 300, pluginMinW: 260,
		barMin: 28, barPad: 24, barText: 14,
		title: 30, titleWeight: 800,
		option:       28,
		button:       pillSize,
		chip:         chipSize{30, 30, 12.5},
		dialogRadius: 20,
	},
	formSplit: {
		sidebar: 260, navRow: 44, navText: 16, navIcon: 20,
		pagePad:  24,
		cardMinW: 116, cardGap: 16, rowGap: 24,
		actorMinW: 280, pluginMinW: 260,
		barMin: 50, barText: 17,
		title: 34, titleWeight: 700,
		option:       44,
		hit:          44,
		button:       buttonSize{44, 15},
		chip:         chipSize{34, 44, 14},
		dialogRadius: 28,
	},
	formTabs: {
		navRow: 44, navText: 16, navIcon: 20,
		pagePad:  16,
		cardMinW: 104, cardGap: 10, rowGap: 20,
		actorMinW: 280, pluginMinW: 300,
		barMin: 44, barText: 17,
		title: 34, titleWeight: 700,
		option:       44,
		hit:          44,
		button:       buttonSize{44, 15},
		chip:         chipSize{34, 44, 14},
		dialogRadius: 28,
	},
}

// m is the metrics of the form of this frame.
func (app *App) m() *metrics { return &metricsOf[app.form] }

// columns fits cards of at least cardMinW in width w: how many, and how
// wide each.
func (m *metrics) columns(w float32) (int, float32) {
	n := max(2, int((w+m.cardGap)/(m.cardMinW+m.cardGap)))
	return n, (w - m.cardGap*float32(n-1)) / float32(n)
}
