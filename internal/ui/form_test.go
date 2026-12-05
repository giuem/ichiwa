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
