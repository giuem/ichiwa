package ui

import (
	"context"
	"errors"
	"image"
	"image/color"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/source"
)

// Sign-in (docs/plugin-design.md §8 登录): the window that shows while a
// source signs in, its QR code, and the source's sign-in page in a window
// of its own.

// signInState is the view's state of the sign-in window.
type signInState struct {
	shown *core.SigningIn // the sign-in the window was opened for
	open  bool
	// qr is the QR code drawn, of qrText.
	qr     *ui.Bitmap
	qrText string
}

// signInDialog shows the sign-in under way: the source's QR code and what
// it says, or that its page shows in another window, and "取消".
func (app *App) signInDialog(c *ui.Context) {
	si, st := app.SigningIn, &app.signIn
	if si != st.shown {
		st.shown, st.open = si, si != nil
	}
	if si == nil {
		return
	}
	if !st.open { // closed with Esc or a click beside it
		app.CancelSignIn()
		st.shown = nil
		return
	}
	if si.Prompt.QR != st.qrText {
		st.qrText, st.qr = si.Prompt.QR, qrBitmap(si.Prompt.QR)
	}
	p := app.pal
	title := "登录" + si.Name
	ui.DialogBase(c, &st.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.4))
		panel.Width(360).Radius(16).Background(p.bg).Padding(24).Gap(14).AlignItems(ui.Center).
			Shadow(0, 16, 48, 0, ui.RGBA(0, 0, 0, 0.3)).Label(title)
		if p.dark {
			panel.Border(1, p.hairline)
		}
		ui.Text(c, title).FontSize(17).Bold().TextColor(p.text).Role(ui.RoleHeading).Level(2)
		switch {
		case si.Err != "":
			ui.Text(c, "登录失败："+si.Err).FontSize(13.5).LineHeight(1.5).TextColor(p.text).Role(ui.RoleAlert).TextAlign(ui.Center)
		case si.Web:
			ui.Text(c, "在打开的窗口里登录。登录完成后窗口会自动关闭。").FontSize(13.5).LineHeight(1.5).TextColor(p.muted).TextAlign(ui.Center)
		default:
			if st.qr != nil {
				// A white square with a margin, as phones read it best.
				ui.Box(c).Size(212, 212).Radius(10).Background(white).Center().Children(func() {
					ui.Image(c, st.qr).Size(188, 188).Label("登录二维码")
				})
			} else if si.Prompt.Text == "" {
				ui.Spinner(c)
			}
			text := si.Prompt.Text
			if text == "" {
				text = "正在登录…"
			}
			ui.Text(c, text).FontSize(13.5).LineHeight(1.5).TextColor(p.muted).TextAlign(ui.Center)
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(4, 0, 0).AlignSelf(ui.Stretch).Children(func() {
			if si.Err != "" {
				app.secondary(c, nil, "关闭").OnClick(app.CancelSignIn)
				id := si.SourceID
				app.primary(c, nil, "重试").OnClick(func() { app.CancelSignIn(); app.SignIn(id) })
				return
			}
			app.secondary(c, nil, "取消").OnClick(app.CancelSignIn)
		})
	})
}

// qrBitmap draws text as a QR code, one pixel a module, which the view
// scales up without smoothing; nil for no text or one too long.
func qrBitmap(text string) *ui.Bitmap {
	img := qrImage(text)
	if img == nil {
		return nil
	}
	return ui.NewBitmap(img).Pixelated()
}

// qrImage is the QR code of text with a quiet zone of one module (the
// view puts it on a white margin), nil for none.
func qrImage(text string) *image.Gray {
	if text == "" {
		return nil
	}
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		log.Printf("sign-in QR code: %v", err)
		return nil
	}
	n := code.Size + 2
	img := image.NewGray(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			v := uint8(255)
			if code.Black(x-1, y-1) {
				v = 0
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img
}

// signInButton is the way to sign in where a source wants the user
// signed in (§10), and when it cannot, the way to its settings.
func (app *App) signInNeeded(c *ui.Context, s source.Source, title, detail string) {
	id := s.Info().ID
	app.centeredAction(c, iconUser, title, detail, iconUser, "登录", func() { app.SignIn(id) })
}

const (
	// webSignInPoll is how often the sign-in page's cookies are looked
	// at for those the source waits for.
	webSignInPoll = 400 * time.Millisecond
)

// webSignIn shows a source's sign-in page in a window of its own, over the
// app's, in a session of its own kept in memory: it sees no other page's
// data and is forgotten when the window closes. It returns the Cookie
// header of o.CookiesOf once the cookies o.Until names are all there,
// and closes the window; the user closing it first, or ctx ending, gives
// up.
func (app *App) webSignIn(ctx context.Context, o source.WebSignIn) (string, error) {
	var available bool
	mygo.RunOnMain(func() { available = mygo.WebViewAvailable() })
	if !available {
		return "", errors.New("这台电脑不能显示登录网页")
	}
	session := mygo.NewEphemeralSession()
	var win *mygo.Window
	mygo.RunOnMain(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "登录" + o.Name,
			URL:       o.URL,
			Width:     480,
			Height:    680,
			MinWidth:  360,
			MinHeight: 480,
			Parent:    app.win,
			Page:      mygo.PageOptions{Session: session, UserAgent: o.UserAgent, Untrusted: true},
		})
	})
	closed := make(chan struct{})
	win.OnClosed(func() { close(closed) })
	defer win.Close()
	tick := time.NewTicker(webSignInPoll)
	defer tick.Stop()
	for {
		select {
		case <-closed:
			return "", source.ErrSignInClosed
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
			cookies, err := session.Cookies.List(mygo.CookieFilter{URL: o.CookiesOf})
			if err != nil {
				log.Printf("sign-in page of %s: %v", o.Source, err)
				continue
			}
			if header, ok := cookieHeader(cookies, o.Until); ok {
				return header, nil
			}
		}
	}
}

// cookieHeader is the Cookie header that sends cookies, once those named
// in until are all among them with a value.
func cookieHeader(cookies []mygo.Cookie, until []string) (string, bool) {
	have := map[string]bool{}
	parts := make([]string, 0, len(cookies))
	for _, c := range cookies {
		if c.Value == "" {
			continue
		}
		have[c.Name] = true
		parts = append(parts, c.Name+"="+c.Value)
	}
	for _, name := range until {
		if !have[name] {
			return "", false
		}
	}
	return strings.Join(parts, "; "), true
}

// openExternal opens an https page in the user's browser.
func openExternal(url string) error { return mygo.Shell.OpenExternal(url) }
