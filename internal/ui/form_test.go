package ui

import "testing"

func TestFormFor(t *testing.T) {
	for _, tc := range []struct {
		touch bool
		width float32
		want  form
	}{
		{false, 390, formDesktop}, // a narrow window on a computer keeps the sidebar
		{false, 1280, formDesktop},
		{true, 390, formTabs},   // an iPhone
		{true, 320, formTabs},   // an iPad's Slide Over
		{true, 699, formTabs},   // a folded iPhone Duo
		{true, 744, formSplit},  // an iPad mini
		{true, 852, formSplit},  // an iPhone on its side
		{true, 1366, formSplit}, // an iPad Pro
	} {
		if got := formFor(tc.touch, tc.width); got != tc.want {
			t.Errorf("formFor(%v, %v) = %v, want %v", tc.touch, tc.width, got, tc.want)
		}
	}
}

// A phone shows three cards a row, a folded Duo too, and wider windows
// more; a phone's Slide Over two.
func TestCardsPerRow(t *testing.T) {
	for _, tc := range []struct {
		width float32
		want  int
	}{
		{393, 3}, // an iPhone
		{402, 3}, // an iPhone Pro
		{466, 3}, // a folded iPhone Duo
		{669, 5}, // an unfolded iPhone Duo held upright
		{320, 2}, // an iPad's Slide Over
		{834, 4}, // an iPad held upright
	} {
		m := &metricsOf[formFor(true, tc.width)]
		if n, _ := m.columns(tc.width - m.sidebar - 2*m.pagePad - m.scrollbar); n != tc.want {
			t.Errorf("%v wide: %d cards a row, want %d", tc.width, n, tc.want)
		}
	}
}

// What a finger taps is at least 44 DIPs, as Apple's guidelines ask.
func TestTouchTargets(t *testing.T) {
	for _, f := range []form{formSplit, formTabs} {
		m := metricsOf[f]
		for name, side := range map[string]float32{"hit": m.hit, "nav row": m.navRow, "option": m.option, "button": m.button.h, "chip": m.chip.hit} {
			if side < 44 {
				t.Errorf("form %d: a %s is %v", f, name, side)
			}
		}
	}
}

// The desktop's grid, under the names TestColumns (watch_test.go) reads.
var (
	cardMinW = metricsOf[formDesktop].cardMinW
	cardGap  = metricsOf[formDesktop].cardGap
)

func columns(w float32) (int, float32) { return metricsOf[formDesktop].columns(w) }
