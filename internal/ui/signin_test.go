package ui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/source"
	"github.com/giuem/ichiwa/internal/source/sourcetest"
)

func TestCookieHeader(t *testing.T) {
	cookies := []mygo.Cookie{{Name: "a", Value: "1"}, {Name: "empty"}, {Name: "SESSION", Value: "x"}}
	if h, ok := cookieHeader(cookies, []string{"SESSION"}); !ok || h != "a=1; SESSION=x" {
		t.Errorf("header = %q, %v", h, ok)
	}
	if _, ok := cookieHeader(cookies, []string{"SESSION", "empty"}); ok {
		t.Error("a cookie without a value counted")
	}
}

func TestQRImage(t *testing.T) {
	if qrImage("") != nil {
		t.Error("QR of nothing")
	}
	img := qrImage("https://example.test/qr?code=1")
	if img == nil || img.Rect.Dx() < 23 || img.Rect.Dx() != img.Rect.Dy() {
		t.Fatalf("img = %v", img)
	}
	// The quiet zone is white, the finder pattern's corner black.
	if img.GrayAt(0, 0).Y != 255 || img.GrayAt(1, 1).Y != 0 {
		t.Error("not a QR code")
	}
}

// The sources page offers to sign in; the sign-in window shows the
// source's QR code and cancels; signed in, the switcher shows the account.
func TestSignInViews(t *testing.T) {
	q := make(chan func(), 64)
	s := &sourcetest.Source{
		InfoData: source.Info{ID: "acc", Name: "账号", Capabilities: []source.Capability{source.CapAccount}},
		OnNavigation: func(context.Context) ([]source.NavItem, error) {
			return []source.NavItem{{ID: "home", Title: "首页"}}, nil
		},
	}
	finish := make(chan bool, 1)
	s.OnSignIn = func(ctx context.Context) (*source.Account, error) {
		source.SignInHostOf(ctx).Prompt(source.SignInPrompt{QR: "https://example.test/qr", Text: "用手机扫码"})
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-finish:
			return &source.Account{ID: "u", Name: "小明"}, nil
		}
	}
	app := &App{App: core.Headless(testLibrary(t), func(fn func()) { q <- fn }, s), pal: lightPalette(), posters: newPosters(t.TempDir(), func() {})}
	drain := func(until func() bool) {
		t.Helper()
		for !until() {
			select {
			case fn := <-q:
				fn()
			case <-time.After(5 * time.Second):
				t.Fatal("nothing came back")
			}
		}
	}
	app.Go(core.PageSources)
	view := func(c *ui.Context) {
		app.content(c)
		app.signInDialog(c)
	}
	tt := ui.NewTester(view, 1000, 700)
	tt.Frame()
	if err := tt.Click("登录账号"); err != nil {
		t.Fatal(err)
	}
	drain(func() bool { return app.SigningIn != nil && app.SigningIn.Prompt.QR != "" })
	tt.Frame()
	accessOf(t, tt, ui.RoleHeading, "登录账号")
	accessOf(t, tt, ui.RoleImage, "登录二维码")
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.SigningIn != nil {
		t.Fatal("still signing in")
	}

	if err := tt.Click("登录账号"); err != nil {
		t.Fatal(err)
	}
	finish <- true
	drain(func() bool { return app.SigningIn == nil && app.Account(s) != nil })
	tt.Frame()
	accessOf(t, tt, ui.RoleButton, "退出账号的登录")
	side := ui.NewTester(app.sidebar, 220, 600)
	side.Frame()
	accessOf(t, side, ui.RoleMenuButton, "片源：账号，已登录：小明")
}
