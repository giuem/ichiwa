package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A title an ellipsis cuts shows in full as the pointer rests on it, and
// one that fits shows no tip.
func TestFullTipWhenCut(t *testing.T) {
	long := strings.Repeat("一部名字很长的短剧", 4)
	for _, tc := range []struct {
		title string
		tip   bool
	}{{long, true}, {"短剧", false}} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Padding(40).Children(func() {
				fullTip(c, ui.Text(c, tc.title).SingleLine().Width(120), tc.title)
			})
		}, 400, 300)
		tt.Frame()
		tt.Frame()
		tt.Move(60, 48)
		tt.Advance(time.Second)
		tt.Frame()
		// The title shows twice with its tip: once itself, once in the tip.
		n := 0
		for _, s := range tt.Texts() {
			if s == tc.title {
				n++
			}
		}
		if got := n == 2; got != tc.tip {
			t.Errorf("%q: texts %q, want a tip %v", tc.title, tt.Texts(), tc.tip)
		}
	}
}
