package ui

import (
	"context"
	"errors"
	"image"
	"image/color"
	"log"
	"net/url"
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
	// qr is the QR code drawn, of qrText, qrSide points a side.
	qr     *ui.Bitmap
	qrText string
	qrSide float32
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
		st.qrText = si.Prompt.QR
		st.qr, st.qrSide = qrBitmap(si.Prompt.QR)
	}
	p := app.pal
	title := "登录" + si.Name
	ui.DialogBase(c, &st.open, func(backdrop, panel ui.Element) {
		// Only "取消" and Esc give up: a click beside the window, while
		// the user reaches for the phone, does not.
		if backdrop.Clicked() {
			st.open = true
		}
		backdrop.Background(ui.RGBA(0, 0, 0, 0.4))
		panel.Width(max(360, st.qrSide+72)).Radius(16).Background(p.bg).Padding(24).Gap(14).AlignItems(ui.Center).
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
				ui.Box(c).Size(st.qrSide+24, st.qrSide+24).Radius(10).Background(white).Center().Children(func() {
					ui.Image(c, st.qr).Size(st.qrSide, st.qrSide).Label("登录二维码")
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

// qrMinSide is the least side of a QR code drawn, in points.
const qrMinSide = 176

// qrBitmap draws text as a QR code, one pixel a module, which the view
// scales up without smoothing, and the side to show it at: a whole number
// of points a module, at least qrMinSide, so that every module is as wide
// as the others and a long text's code grows rather than its modules
// shrink. nil for no text or one too long.
func qrBitmap(text string) (*ui.Bitmap, float32) {
	img := qrImage(text)
	if img == nil {
		return nil, 0
	}
	return ui.NewBitmap(img).Pixelated(), qrSide(img.Rect.Dx())
}

// qrSide is the side, in points, of a QR code of n modules.
func qrSide(n int) float32 {
	k := max(2, (qrMinSide+n-1)/n)
	return float32(n * k)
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

// signInNeeded is what a page shows where the source wants the user
// signed in (§10): why, and a way to sign in.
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
// and closes the window; the user closing it first gives up
// (source.ErrSignInClosed), and ctx ending closes it.
//
// The page is untrusted: it calls nothing of the app's. It may go to any
// http or https page, as a sign-in goes through the site's other hosts
// and single sign-on, and open windows of its own (a sign-in with
// another account), which share its session and its rules and close with
// it. The title tells the host of the page shown.
func (app *App) webSignIn(ctx context.Context, o source.WebSignIn) (string, error) {
	var available bool
	mygo.RunOnMain(func() { available = mygo.WebViewAvailable() })
	if !available {
		return "", errors.New("这台电脑不能显示登录网页")
	}
	sp := &signInPages{name: o.Name, userAgent: o.UserAgent, session: mygo.NewEphemeralSession()}
	closed := make(chan struct{})
	var win *mygo.Window
	var off func()
	mygo.RunOnMain(func() {
		off = mygo.App.OnWindowCreated(sp.created)
		opts := sp.options(o.URL, app.win)
		opts.URL = o.URL
		opts.Page.Session = sp.session
		win = mygo.NewWindow(opts)
		sp.main = win
		// The rules are in place before the page loads: it loads after.
		sp.guard(win)
		win.OnClosed(func() { close(closed) })
	})
	defer func() {
		mygo.RunOnMain(off)
		sp.close()
		win.Close()
	}()
	tick := time.NewTicker(webSignInPoll)
	defer tick.Stop()
	for {
		select {
		case <-closed:
			return "", source.ErrSignInClosed
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
			cookies, err := sp.session.Cookies.List(mygo.CookieFilter{URL: o.CookiesOf})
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

// signInPages are the windows of one web sign-in: its page, and those the
// page opened.
type signInPages struct {
	name, userAgent string
	session         *mygo.Session
	// opening is set while a window the page asked for is made: the
	// next window created is it (mygo makes it on the main thread, right
	// after the open handler returns).
	opening bool
	popups  []*mygo.Window
	// main is the sign-in's window, under which every window opens;
	// open counts the windows the pages opened that are still open.
	main *mygo.Window
	open int
}

// maxPopups is how many windows a sign-in's pages may have open at once.
const maxPopups = 3

// options are those of a window of the sign-in showing url, over parent.
func (sp *signInPages) options(url string, parent *mygo.Window) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:     signInTitle(sp.name, url),
		Width:     480,
		Height:    680,
		MinWidth:  360,
		MinHeight: 480,
		Parent:    parent,
		Page:      mygo.PageOptions{UserAgent: sp.userAgent, Untrusted: true},
	}
}

// created gives a window the sign-in's page opened its rules.
func (sp *signInPages) created(w *mygo.Window) {
	if !sp.opening || w.Page() == nil {
		return
	}
	sp.opening = false
	sp.popups = append(sp.popups, w)
	sp.open++
	w.OnClosed(func() { mygo.RunOnMain(func() { sp.open-- }) })
	sp.guard(w)
}

// guard keeps a sign-in page to web pages, its title on its host, and
// the windows it opens to the sign-in's.
func (sp *signInPages) guard(w *mygo.Window) {
	pg := w.Page()
	pg.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if !webSignInNavigable(e.URL) {
			e.PreventDefault()
		}
	})
	pg.OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
	pg.OnDidNavigate(func(url string) { w.SetTitle(signInTitle(sp.name, url)) })
	pg.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		opts := sp.popup(req)
		if opts != nil {
			sp.opening = true
		}
		return opts
	})
}

// popup is the window a sign-in page asks to open, nil to refuse: a web
// page, or a blank one the page then sends somewhere, under the sign-in's
// window (mygo keeps it in the opener's session), at most maxPopups at
// once.
func (sp *signInPages) popup(req mygo.WindowOpenRequest) *mygo.WindowOptions {
	if sp.open >= maxPopups {
		return nil
	}
	if req.URL != "" && req.URL != "about:blank" && !webSignInNavigable(req.URL) {
		return nil
	}
	opts := sp.options(req.URL, sp.main)
	return &opts
}

// close closes the windows the page opened.
func (sp *signInPages) close() {
	mygo.RunOnMain(func() {
		for _, w := range sp.popups {
			w.Close()
		}
	})
}

// webSignInNavigable reports whether a sign-in page may go to raw: a web
// page, not a file, a custom scheme of the app's or another app's.
func webSignInNavigable(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// signInTitle is the title of a sign-in window showing raw: the source's
// name, and the host of the page, the one thing a page cannot fake.
func signInTitle(name, raw string) string {
	title := "登录" + name
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
		title += " — " + u.Hostname()
	}
	return title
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
