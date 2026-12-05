package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
)

// settle advances the window's clock until what moves comes to rest.
func settle(tt *ui.Tester) {
	for range 40 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
}

// unavailableShown is the dialog that tells a record's source is off, on
// a window w by h, on a phone's or a tablet's screen with touch.
func unavailableShown(t *testing.T, touch bool, w, h int) (*App, *ui.Tester, ui.AccessInfo) {
	touchOS = touch
	app := tabsApp(t, true)
	app.Unavailable = &core.Unavailable{Source: "b", Name: "乙片源", Title: "长安", Installed: true}
	tt := screen(app, w, h)
	settle(tt)
	return app, tt, accessOf(t, tt, ui.RoleDialog, "片源不可用")
}

// A dialog is a card in the middle of a computer's window and of a
// tablet's screen, and a sheet along the bottom of a phone's, as wide as
// it.
func TestDialogsShowAsTheFormDoes(t *testing.T) {
	onTouch(t)
	for _, tc := range []struct {
		name  string
		touch bool
		w, h  int
		sheet bool
	}{
		{"a computer", false, 1100, 760, false},
		{"a tablet", true, 1180, 820, false},
		{"a phone", true, 402, 874, true},
		{"a folded Duo", true, 466, 678, true},
	} {
		_, _, d := unavailableShown(t, tc.touch, tc.w, tc.h)
		b := d.Bounds
		if tc.sheet {
			if b.X != 0 || b.W != float32(tc.w) || b.Y+b.H < float32(tc.h)-0.5 {
				t.Errorf("%s: the dialog is at %+v, not a sheet along the bottom", tc.name, b)
			}
			continue
		}
		if b.W > 400 || abs32(b.X+b.W/2-float32(tc.w)/2) > 0.5 || b.Y+b.H > float32(tc.h)-12 {
			t.Errorf("%s: the dialog is at %+v, not a card in the middle", tc.name, b)
		}
	}
}

// A phone's sheet goes away dragged down, and stays dragged a little and
// let go.
func TestSheetDraggedAway(t *testing.T) {
	onTouch(t)
	app, tt, d := unavailableShown(t, true, 402, 874)
	x, y := d.Bounds.X+d.Bounds.W/2, d.Bounds.Y+20
	tt.FingerDown(x, y)
	for i := 1; i <= 4; i++ {
		tt.Advance(100 * time.Millisecond)
		tt.FingerMove(x, y+float32(i)*10)
	}
	tt.Advance(300 * time.Millisecond) // held still: not thrown
	tt.FingerMove(x, y+40)
	tt.FingerUp(x, y+40)
	settle(tt)
	if app.Unavailable == nil {
		t.Fatal("a sheet dragged a little went away")
	}
	tt.FingerDown(x, y)
	for i := 1; i <= 10; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(x, y+float32(i)*40)
	}
	tt.FingerUp(x, y+400)
	settle(tt)
	if app.Unavailable != nil {
		t.Error("a sheet dragged down stays")
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, "片源不可用"); ok {
		t.Error("the sheet dragged down still shows")
	}
}

// A phone's sheet keeps its buttons clear of the home indicator, and
// shares its width between them.
func TestSheetButtons(t *testing.T) {
	onTouch(t)
	_, tt, _ := unavailableShown(t, true, 402, 874)
	ok, mine := accessOf(t, tt, ui.RoleButton, "好"), accessOf(t, tt, ui.RoleButton, "管理片源")
	if ok.Bounds.Y+ok.Bounds.H > 874-34 {
		t.Errorf("the buttons end at %v, over the home indicator", ok.Bounds.Y+ok.Bounds.H)
	}
	if ok.Bounds.H < 44 || abs32(ok.Bounds.W-mine.Bounds.W) > 0.5 || ok.Bounds.W < 150 {
		t.Errorf("the buttons are %+v and %+v", ok.Bounds, mine.Bounds)
	}
}

// A sheet that opens while the app runs comes up by itself: it asks for
// the frames it needs, and no hand turns them.
func TestSheetComesUpOnItsOwn(t *testing.T) {
	onTouch(t)
	touchOS = true
	app := tabsApp(t, true)
	tt := screen(app, 402, 874)
	settle(tt)
	app.Unavailable = &core.Unavailable{Source: "b", Name: "乙片源", Title: "长安", Installed: true}
	tt.Frame() // the one frame the change itself asks for
	for range 20 {
		tt.Advance(50 * time.Millisecond) // only the frames the view asks for
	}
	d := accessOf(t, tt, ui.RoleDialog, "片源不可用")
	if d.Bounds.Y+d.Bounds.H < 874-0.5 {
		t.Errorf("the sheet rests at %+v, not up along the bottom", d.Bounds)
	}
}
