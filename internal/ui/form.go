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
