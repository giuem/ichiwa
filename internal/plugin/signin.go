package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/MoeForge/moejs"

	"github.com/giuem/ichiwa/internal/netguard"
	"github.com/giuem/ichiwa/internal/source"
)

// Sign-in (docs/plugin-design.md §8 登录): the exports account, signIn
// and signOut, and the host API only signIn may use: host.signInPrompt,
// host.webSignIn, host.waitForRedirect and host.openURL. What the user
// sees goes through the source.SignInHost the app passes in the context
// of SignIn.

// SignInTimeout is how long signIn may run (§8).
const SignInTimeout = 5 * time.Minute

// Limits of the sign-in host API.
const (
	maxSignInOptions = 64 << 10
	maxUntil         = 16
	maxCookieName    = 256
	maxUserAgent     = 512
	maxSignInURL     = 8192
	maxRedirectQuery = 64
	maxRedirectPath  = 1024
	minRedirectPort  = 1024
	// maxOpenURL and maxRedirects are how many times one signIn may open a
	// page in the browser and listen for a redirect.
	maxOpenURL   = 8
	maxRedirects = 8
	// closeGrace is how long a plugin has, once the user closed its
	// sign-in page, to end signIn on its own before it is stopped.
	closeGrace = time.Second
)

// errNotInSignIn is a sign-in host API called outside signIn.
var errNotInSignIn = errors.New("只能在 signIn 里调用")

// errNoSignInHost is a sign-in host API called where nothing can show it,
// such as a command line that does not.
var errNoSignInHost = errors.New("这里不能登录")

// redirectPage is what the browser shows once it came back to
// waitForRedirect.
const redirectPage = `<!doctype html><meta charset="utf-8"><title>一集</title>` +
	`<body style="font:16px -apple-system,sans-serif;text-align:center;padding-top:20vh">` +
	`<p>登录完成，可以关掉这个页面，回到一集。</p></body>`

func (p *Plugin) Account(ctx context.Context) (*source.Account, error) {
	if !p.has(source.CapAccount) {
		return nil, source.ErrUnsupported
	}
	if err := p.ready(); err != nil {
		return nil, err
	}
	raw, err := p.Call(ctx, "account", nil)
	if err != nil {
		return nil, err
	}
	return source.DecodeAccount(raw, true, p.clean())
}

// SignIn calls signIn with the source.SignInHost of ctx, which shows what
// the plugin asks to. A user who closes the page of host.webSignIn gave
// up: the call then fails with context.Canceled whatever the plugin did
// of it.
func (p *Plugin) SignIn(ctx context.Context) (*source.Account, error) {
	if !p.has(source.CapAccount) {
		return nil, source.ErrUnsupported
	}
	if err := p.ready(); err != nil {
		return nil, err
	}
	outer := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var closed atomic.Bool
	if h := source.SignInHostOf(ctx); h != nil {
		ctx = source.WithSignInHost(ctx, &watchedHost{SignInHost: h, closed: &closed, stop: cancel})
	}
	raw, err := p.Call(ctx, "signIn", nil)
	// Closed is given up, whatever the plugin made of it: an account it
	// returned all the same included.
	if closed.Load() && outer.Err() == nil {
		return nil, context.Canceled
	}
	if err != nil {
		return nil, err
	}
	a, err := source.DecodeAccount(raw, false, p.clean())
	if err != nil {
		p.logs.Hostf("signIn 返回的账号不合格：%v", describeErr(err))
	}
	return a, err
}

func (p *Plugin) SignOut(ctx context.Context) error {
	if !p.has(source.CapAccount) {
		return source.ErrUnsupported
	}
	if err := p.ready(); err != nil {
		return err
	}
	_, err := p.Call(ctx, "signOut", nil)
	return err
}

// watchedHost notes the user closing a sign-in page, and stops the call
// a moment after: the plugin gets the AbortError to clean up, not to go
// on waiting.
type watchedHost struct {
	source.SignInHost
	closed *atomic.Bool
	stop   context.CancelFunc
}

func (h *watchedHost) WebSignIn(ctx context.Context, o source.WebSignIn) (string, error) {
	cookie, err := h.SignInHost.WebSignIn(ctx, o)
	if errors.Is(err, source.ErrSignInClosed) {
		h.closed.Store(true)
		time.AfterFunc(closeGrace, h.stop)
	}
	return cookie, err
}

// signInHost is the host of a sign-in API call: an error outside signIn,
// or when nothing shows it.
func (c *callState) signInHost() (source.SignInHost, error) {
	if !c.inSignIn {
		return nil, errNotInSignIn
	}
	if c.signIn == nil {
		return nil, errNoSignInHost
	}
	return c.signIn, nil
}

// options reads an options object of the sign-in API into target.
func (c *callState) options(v moejs.Value, name string, target any) error {
	if !v.IsObject() {
		return fmt.Errorf("%s 需要一个选项对象", name)
	}
	if err := c.rt.UnmarshalWith(v, target, moejs.DecodeOptions{MaxBytes: maxSignInOptions}); err != nil {
		return fmt.Errorf("%s 的选项不对：%v", name, err)
	}
	return nil
}

func (c *callState) signInPrompt(_ *moejs.Realm, a []moejs.Value) (moejs.Value, error) {
	h, err := c.signInHost()
	if err != nil {
		return moejs.Undefined(), err
	}
	var o struct {
		QR   *string `json:"qr"`
		Text *string `json:"text"`
	}
	if err := c.options(moejs.Arg(a, 0), "signInPrompt", &o); err != nil {
		return moejs.Undefined(), err
	}
	pr, err := checkPrompt(deref(o.QR), deref(o.Text))
	if err != nil {
		return moejs.Undefined(), err
	}
	h.Prompt(pr)
	return moejs.Undefined(), nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// checkPrompt checks what signInPrompt shows (§8): a QR code of at most
// MaxSignInQRBytes, and a line of at most MaxSignInTextRunes.
func checkPrompt(qr, text string) (source.SignInPrompt, error) {
	if len(qr) > source.MaxSignInQRBytes {
		return source.SignInPrompt{}, fmt.Errorf("qr 超过了 %d 字节", source.MaxSignInQRBytes)
	}
	// Line breaks, control and bidirectional characters go (§13).
	text = source.CleanText(text, 0)
	if utf8.RuneCountInString(text) > source.MaxSignInTextRunes {
		return source.SignInPrompt{}, fmt.Errorf("text 超过了 %d 字", source.MaxSignInTextRunes)
	}
	return source.SignInPrompt{QR: qr, Text: text}, nil
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f || r == ' ' || r == ' ' })
}

func (c *callState) openURL(_ *moejs.Realm, a []moejs.Value) (moejs.Value, error) {
	h, err := c.signInHost()
	if err != nil {
		return moejs.Undefined(), err
	}
	raw := c.str(moejs.Arg(a, 0))
	u, err := httpsURL(raw, "openURL 的地址")
	if err != nil {
		return moejs.Undefined(), err
	}
	if !reaches(c.policy, u) {
		return moejs.Undefined(), fmt.Errorf("openURL 的地址不在 permissions.network 里：%s", u.Hostname())
	}
	if c.opened.Add(1) > maxOpenURL {
		return moejs.Undefined(), fmt.Errorf("一次 signIn 最多打开 %d 个网页", maxOpenURL)
	}
	return moejs.Undefined(), h.OpenURL(raw)
}

// httpsURL parses an https address with a host and no user info.
func httpsURL(raw, what string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxSignInURL || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || hasControl(raw) {
		return nil, fmt.Errorf("%s必须是 https 网址：%s", what, truncate(raw, 200))
	}
	return u, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// webSignInOptions are host.webSignIn's options.
type webSignInOptions struct {
	URL       string   `json:"url"`
	CookiesOf string   `json:"cookiesOf"`
	Until     []string `json:"until"`
	UserAgent string   `json:"userAgent"`
}

// checkWebSignIn checks host.webSignIn's options against the plugin's
// policy (§8): a page on https that the plugin reaches, cookies of an
// address it reaches, the names of the cookies to wait for.
func checkWebSignIn(o webSignInOptions, pol netguard.Policy) error {
	u, err := httpsURL(o.URL, "webSignIn 的 url ")
	if err != nil {
		return err
	}
	if !reaches(pol, u) {
		return fmt.Errorf("webSignIn 的 url 不在 permissions.network 里：%s", u.Hostname())
	}
	cu, err := url.Parse(o.CookiesOf)
	if err != nil || (cu.Scheme != "https" && cu.Scheme != "http") || cu.Hostname() == "" || hasControl(o.CookiesOf) {
		return fmt.Errorf("webSignIn 的 cookiesOf 必须是网址：%s", truncate(o.CookiesOf, 200))
	}
	if !reaches(pol, cu) {
		return fmt.Errorf("webSignIn 的 cookiesOf 不在 permissions.network 里：%s", cu.Hostname())
	}
	if len(o.Until) == 0 || len(o.Until) > maxUntil {
		return fmt.Errorf("webSignIn 的 until 要列出 1 到 %d 个 Cookie 名", maxUntil)
	}
	for _, name := range o.Until {
		if !cookieName(name) {
			return fmt.Errorf("webSignIn 的 until 里有不合格的 Cookie 名：%q", truncate(name, 64))
		}
	}
	if utf8.RuneCountInString(o.UserAgent) > maxUserAgent || hasControl(o.UserAgent) {
		return errors.New("webSignIn 的 userAgent 太长或者有控制字符")
	}
	return nil
}

// reaches is pol.AllowsURL, but a page of any host ("*") must have the
// name of a public site: the browser and the sign-in page are not behind
// the guard. Where a name resolves to, and where a page redirects to,
// is not checked (§8).
func reaches(pol netguard.Policy, u *url.URL) bool {
	if !pol.AllowsURL(u) {
		return false
	}
	if _, ok := pol.ServerOf(u); ok || pol.Hosts.AllowsURL(u) {
		return true
	}
	return netguard.PublicName(u.Hostname())
}

// cookieName reports whether s is a cookie name (RFC 6265 token).
func cookieName(s string) bool {
	if s == "" || len(s) > maxCookieName {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b <= 0x20 || b >= 0x7f || strings.IndexByte(`()<>@,;:\"/[]?={}`, b) >= 0 {
			return false
		}
	}
	return true
}

func (c *callState) webSignIn(_ *moejs.Realm, a []moejs.Value) (moejs.Value, error) {
	h, err := c.signInHost()
	if err != nil {
		return moejs.Undefined(), err
	}
	var o webSignInOptions
	if err := c.options(moejs.Arg(a, 0), "webSignIn", &o); err != nil {
		return moejs.Undefined(), err
	}
	if err := checkWebSignIn(o, c.policy); err != nil {
		return moejs.Undefined(), err
	}
	if !c.webOpen.CompareAndSwap(false, true) {
		return moejs.Undefined(), errors.New("已经有一个登录网页开着")
	}
	m := c.p.Manifest()
	req := source.WebSignIn{Source: m.ID, Name: m.Name, URL: o.URL, CookiesOf: o.CookiesOf, Until: o.Until, UserAgent: o.UserAgent}
	promise, settle := c.loop.NewPromise()
	ctx := c.ctx
	go func() {
		cookie, err := h.WebSignIn(ctx, req)
		c.webOpen.Store(false)
		settle(func(rt *moejs.Runtime) (moejs.Value, error) {
			switch {
			case errors.Is(err, source.ErrSignInClosed):
				// The helper turns it into an AbortError.
				return rt.FromGo(map[string]any{"closed": true})
			case err != nil:
				return moejs.Undefined(), err
			}
			return rt.FromGo(map[string]any{"cookie": cookie})
		})
	}()
	return promise, nil
}

func (c *callState) waitForRedirect(_ *moejs.Realm, a []moejs.Value) (moejs.Value, error) {
	if _, err := c.signInHost(); err != nil && !errors.Is(err, errNoSignInHost) {
		return moejs.Undefined(), err
	}
	var o struct {
		Port json.Number `json:"port"`
		Path string      `json:"path"`
	}
	if err := c.options(moejs.Arg(a, 0), "waitForRedirect", &o); err != nil {
		return moejs.Undefined(), err
	}
	port, err := strconv.Atoi(o.Port.String())
	if err != nil || port < minRedirectPort || port > 65535 {
		return moejs.Undefined(), fmt.Errorf("waitForRedirect 的 port 必须是 %d 到 65535 之间的整数", minRedirectPort)
	}
	if o.Path != "" && (!strings.HasPrefix(o.Path, "/") || len(o.Path) > maxRedirectPath || hasControl(o.Path)) {
		return moejs.Undefined(), errors.New("waitForRedirect 的 path 必须以 / 开头")
	}
	if c.redirects.Add(1) > maxRedirects {
		return moejs.Undefined(), fmt.Errorf("一次 signIn 最多等 %d 次跳转", maxRedirects)
	}
	if !c.listening.CompareAndSwap(false, true) {
		return moejs.Undefined(), errors.New("已经在等一次跳转了")
	}
	l, err := listenRedirect(port)
	if err != nil {
		c.listening.Store(false)
		return moejs.Undefined(), err
	}
	promise, settle := c.loop.NewPromise()
	ctx := c.ctx
	go func() {
		q, err := awaitRedirect(ctx, l, o.Path)
		c.listening.Store(false)
		settle(func(rt *moejs.Runtime) (moejs.Value, error) {
			if err != nil {
				return moejs.Undefined(), err
			}
			return rt.FromGo(q)
		})
	}()
	return promise, nil
}

// listenRedirect listens on 127.0.0.1:port for the redirect. A port that
// something on this machine already serves, on 127.0.0.1 or ::1 (or on
// every address, which a listener of 127.0.0.1 alone may still bind
// beside on macOS), is refused, so as not to stand in for it; what the
// system said is not told, so the plugin learns nothing more of the
// machine's ports.
func listenRedirect(port int) (net.Listener, error) {
	busy := fmt.Errorf("端口 %d 已被占用，不能在上面等待跳转", port)
	for _, host := range []string{"127.0.0.1", "::1"} {
		if conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 300*time.Millisecond); err == nil {
			conn.Close()
			return nil, busy
		}
	}
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, busy
	}
	return l, nil
}

// awaitRedirect serves l until one request for path ("" for any) comes,
// or ctx ends, then closes it; it returns the query of the request, the
// first value of each key.
func awaitRedirect(ctx context.Context, l net.Listener, path string) (map[string]any, error) {
	got := make(chan map[string]any, 1)
	srv := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    64 << 10,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if path != "" && r.URL.Path != path {
				http.NotFound(w, r)
				return
			}
			q := map[string]any{}
			for k, vs := range r.URL.Query() {
				if len(q) >= maxRedirectQuery {
					break
				}
				q[k] = vs[0]
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = io.WriteString(w, redirectPage)
			select {
			case got <- q:
			default:
			}
		}),
	}
	go func() { _ = srv.Serve(l) }()
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	select {
	case q := <-got:
		return q, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
