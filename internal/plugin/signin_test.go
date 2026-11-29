package plugin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/giuem/ichiwa/internal/netguard"
	"github.com/giuem/ichiwa/internal/source"
)

// fakeSignIn is a source.SignInHost that records what it is asked.
type fakeSignIn struct {
	mu      sync.Mutex
	prompts []source.SignInPrompt
	opened  []string
	webs    []source.WebSignIn
	cookie  string
	webErr  error
	// onOpen runs when the plugin opens a page.
	onOpen func(string)
}

func (f *fakeSignIn) Prompt(p source.SignInPrompt) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, p)
}

func (f *fakeSignIn) OpenURL(u string) error {
	f.mu.Lock()
	f.opened = append(f.opened, u)
	on := f.onOpen
	f.mu.Unlock()
	if on != nil {
		on(u)
	}
	return nil
}

func (f *fakeSignIn) WebSignIn(ctx context.Context, o source.WebSignIn) (string, error) {
	f.mu.Lock()
	f.webs = append(f.webs, o)
	f.mu.Unlock()
	return f.cookie, f.webErr
}

func accountPlugin(t *testing.T, mode string) *Plugin {
	t.Helper()
	p := open(t, "account", Options{})
	if mode != "" {
		if err := p.storage.Set("mode", mode); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestAccountCapability(t *testing.T) {
	p := accountPlugin(t, "")
	if !p.Info().Has(source.CapAccount) {
		t.Fatal("no account capability")
	}
	ctx := context.Background()
	a, err := p.Account(ctx)
	if err != nil || a != nil {
		t.Fatalf("Account before sign-in = %v, %v", a, err)
	}
	a, err = p.SignIn(source.WithSignInHost(ctx, &fakeSignIn{}))
	if err != nil || a == nil || a.ID != "u1" || a.Name != "小明" || a.Image == "" {
		t.Fatalf("SignIn = %+v, %v", a, err)
	}
	if a, err := p.Account(ctx); err != nil || a == nil || a.Name != "小明" {
		t.Fatalf("Account = %+v, %v", a, err)
	}
	if err := p.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	if a, err := p.Account(ctx); err != nil || a != nil {
		t.Fatalf("Account after sign-out = %+v, %v", a, err)
	}
}

func TestSignInPrompt(t *testing.T) {
	p := accountPlugin(t, "qr")
	h := &fakeSignIn{}
	if _, err := p.SignIn(source.WithSignInHost(context.Background(), h)); err != nil {
		t.Fatal(err)
	}
	if len(h.prompts) != 2 || h.prompts[1].QR != "https://example.test/qr?code=2" || h.prompts[1].Text != "换了一个码" {
		t.Fatalf("prompts = %+v", h.prompts)
	}
	for _, mode := range []string{"longQR", "longText"} {
		p := accountPlugin(t, mode)
		_, err := p.SignIn(source.WithSignInHost(context.Background(), &fakeSignIn{}))
		if code(err) != source.ErrPlugin {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

func TestSignInAPIOnlyInSignIn(t *testing.T) {
	p := accountPlugin(t, "")
	ctx := source.WithSignInHost(context.Background(), &fakeSignIn{})
	page, err := p.Collection(ctx, source.CollectionRequest{ID: "misuse"})
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(page.Title, "|")
	if len(parts) != 4 {
		t.Fatalf("title = %q", page.Title)
	}
	for i, s := range parts {
		if !strings.Contains(s, "只能在 signIn 里调用") {
			t.Errorf("call %d outside signIn: %q", i, s)
		}
	}
}

func TestWebSignIn(t *testing.T) {
	p := accountPlugin(t, "web")
	h := &fakeSignIn{cookie: "SESSION=abc; uid=1"}
	if _, err := p.SignIn(source.WithSignInHost(context.Background(), h)); err != nil {
		t.Fatal(err)
	}
	if len(h.webs) != 1 {
		t.Fatalf("webs = %+v", h.webs)
	}
	w := h.webs[0]
	if w.Source != "account" || w.Name != "账号片源" || w.URL != "https://www.example.test/login" || w.CookiesOf != "https://api.example.test/" || len(w.Until) != 1 || w.UserAgent != "UA" {
		t.Errorf("web = %+v", w)
	}
	if v, _ := p.storage.Get("cookie"); v != "SESSION=abc; uid=1" {
		t.Errorf("cookie = %q", v)
	}
}

func TestWebSignInClosedIsCanceled(t *testing.T) {
	p := accountPlugin(t, "webAbort")
	h := &fakeSignIn{webErr: source.ErrSignInClosed}
	_, err := p.SignIn(source.WithSignInHost(context.Background(), h))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if v, _ := p.storage.Get("abort"); v != "AbortError" {
		t.Errorf("thrown = %q", v)
	}
}

func TestWebSignInChecks(t *testing.T) {
	for _, tc := range []struct{ url, cookiesOf, until, want string }{
		{"http://www.example.test/", "", "", "https"},
		{"https://evil.test/", "", "", "url 不在"},
		{"https://user:pw@www.example.test/", "", "", "https"},
		{"https://www.example.test/", "https://evil.test/", "", "cookiesOf"},
		{"https://www.example.test/", "", "[]", "until"},
		{"https://www.example.test/", "", `["a;b"]`, "until"},
	} {
		p := accountPlugin(t, "webBad")
		p.storage.Set("url", tc.url)
		if tc.cookiesOf != "" {
			p.storage.Set("cookiesOf", tc.cookiesOf)
		}
		if tc.until != "" {
			p.storage.Set("until", tc.until)
		}
		h := &fakeSignIn{}
		a, err := p.SignIn(source.WithSignInHost(context.Background(), h))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(a.Name, tc.want) || len(h.webs) != 0 {
			t.Errorf("%+v: %q, webs %d", tc, a.Name, len(h.webs))
		}
	}
}

func TestWebSignInAnyHost(t *testing.T) {
	pol := netguard.Policy{Any: true}
	for raw, want := range map[string]bool{
		"https://login.example.com/": true,
		"https://127.0.0.1/":         false,
		"https://localhost/":         false,
		"https://[::1]/":             false,
		"https://intranet/":          false,
		"https://127.1/":             false,
		"https://0x7f.0.0.1/":        false,
		"https://0177.0.0.1/":        false,
		"https://router.local/":      false,
	} {
		err := checkWebSignIn(webSignInOptions{URL: raw, CookiesOf: "https://login.example.com/", Until: []string{"a"}}, pol)
		if (err == nil) != want {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestWaitForRedirect(t *testing.T) {
	port := freePort(t)
	p := accountPlugin(t, "redirect")
	p.storage.Set("port", fmt.Sprint(port))
	h := &fakeSignIn{}
	h.onOpen = func(string) {
		go func() {
			base := fmt.Sprintf("http://127.0.0.1:%d", port)
			for range 50 {
				resp, err := http.Get(base + "/other")
				if err == nil {
					resp.Body.Close()
					if resp.StatusCode != http.StatusNotFound {
						t.Errorf("other path: %d", resp.StatusCode)
					}
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			resp, err := http.Get(base + "/cb?code=xyz&state=1")
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		}()
	}
	if _, err := p.SignIn(source.WithSignInHost(context.Background(), h)); err != nil {
		t.Fatal(err)
	}
	if v, _ := p.storage.Get("code"); v != "xyz" {
		t.Errorf("code = %q", v)
	}
	if len(h.opened) != 1 || h.opened[0] != "https://www.example.test/oauth" {
		t.Errorf("opened = %v", h.opened)
	}
	// The listener is closed once the redirect came.
	time.Sleep(50 * time.Millisecond)
	if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
		c.Close()
		t.Error("still listening")
	}
}

func TestWaitForRedirectPort(t *testing.T) {
	p := accountPlugin(t, "badPort")
	a, err := p.SignIn(source.WithSignInHost(context.Background(), &fakeSignIn{}))
	if err != nil || !strings.Contains(a.Name, "1024") {
		t.Fatalf("%+v, %v", a, err)
	}
}

func TestSignInCancelAndTimeout(t *testing.T) {
	p := accountPlugin(t, "hang")
	h := &fakeSignIn{}
	ctx, cancel := context.WithCancel(source.WithSignInHost(context.Background(), h))
	done := make(chan error, 1)
	go func() { _, err := p.SignIn(ctx); done <- err }()
	for range 100 {
		h.mu.Lock()
		n := len(h.prompts)
		h.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop signIn")
	}

	if p.timeout("signIn") != SignInTimeout {
		t.Errorf("timeout = %v", p.timeout("signIn"))
	}
	p = open(t, "account", Options{SignInTimeout: 100 * time.Millisecond})
	p.storage.Set("mode", "hang")
	_, err := p.SignIn(source.WithSignInHost(context.Background(), &fakeSignIn{}))
	if code(err) != source.ErrPlugin || !strings.Contains(source.Message(err), "超时") {
		t.Fatalf("timeout err = %v", err)
	}
}

func TestSignInErrorCode(t *testing.T) {
	p := accountPlugin(t, "")
	_, err := p.Collection(context.Background(), source.CollectionRequest{ID: "needLogin"})
	if code(err) != source.ErrSignIn || source.Message(err) != "登录后才能看" {
		t.Fatalf("err = %v (%s)", err, code(err))
	}
}

func TestSignInWithoutHost(t *testing.T) {
	p := accountPlugin(t, "qr")
	_, err := p.SignIn(context.Background())
	if code(err) != source.ErrPlugin {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(p.Logs().Text(), "这里不能登录") {
		t.Errorf("log = %s", p.Logs().Text())
	}
}

func TestSignInErrorWithoutAccount(t *testing.T) {
	dir := writeDir(t, map[string]string{
		"plugin.json": `{"id":"noacct","name":"n","kind":"source","version":"0.0.1","apiVersion":1,"main":"index.js","permissions":{"network":["example.test"]}}`,
		"index.js": `export function navigation() { throw host.error("signIn", "要登录"); }
export function collection() { return { items: [], error: { code: "signIn" } }; }
export function media() {} export function play() {}`,
	})
	p, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Navigation(context.Background()); code(err) != source.ErrPlugin {
		t.Errorf("navigation: %v (%s)", err, code(err))
	}
	if _, err := p.Collection(context.Background(), source.CollectionRequest{ID: "a"}); code(err) != source.ErrPlugin {
		t.Errorf("collection: %v (%s)", err, code(err))
	}
	if _, err := p.SignIn(context.Background()); !errors.Is(err, source.ErrUnsupported) {
		t.Errorf("SignIn: %v", err)
	}
}

func TestWebSignInClosedButSwallowed(t *testing.T) {
	// The plugin catches the AbortError and returns an account all the same.
	p := accountPlugin(t, "webSwallow")
	_, err := p.SignIn(source.WithSignInHost(context.Background(), &fakeSignIn{webErr: source.ErrSignInClosed}))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("returned: %v", err)
	}
	// Or goes on waiting: it is stopped.
	p = accountPlugin(t, "webSwallow")
	p.storage.Set("wait", "1")
	start := time.Now()
	_, err = p.SignIn(source.WithSignInHost(context.Background(), &fakeSignIn{webErr: source.ErrSignInClosed}))
	if !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
		t.Fatalf("waited: %v after %v", err, time.Since(start))
	}
}

func TestWebSignInOtherErrorRejects(t *testing.T) {
	p := accountPlugin(t, "web")
	_, err := p.SignIn(source.WithSignInHost(context.Background(), &fakeSignIn{webErr: errors.New("不能显示")}))
	if code(err) != source.ErrPlugin {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenURLLimits(t *testing.T) {
	p := accountPlugin(t, "openOutside")
	h := &fakeSignIn{}
	a, err := p.SignIn(source.WithSignInHost(context.Background(), h))
	if err != nil || !strings.Contains(a.Name, "permissions") || len(h.opened) != 0 {
		t.Fatalf("outside: %+v %v %v", a, err, h.opened)
	}
	p = accountPlugin(t, "openMany")
	h = &fakeSignIn{}
	a, err = p.SignIn(source.WithSignInHost(context.Background(), h))
	if err != nil || !strings.Contains(a.Name, "最多") || len(h.opened) != maxOpenURL {
		t.Fatalf("many: %+v %v %d", a, err, len(h.opened))
	}
}

func TestWaitForRedirectOneAtATime(t *testing.T) {
	p := accountPlugin(t, "twoRedirects")
	p.storage.Set("port", fmt.Sprint(freePort(t)))
	a, err := p.SignIn(source.WithSignInHost(context.Background(), &fakeSignIn{}))
	if err != nil || !strings.Contains(a.Name, "已经在等") {
		t.Fatalf("%+v, %v", a, err)
	}
}

func TestWaitForRedirectBusyPort(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			continue // no IPv6 here
		}
		port := l.Addr().(*net.TCPAddr).Port
		p := accountPlugin(t, "busyPort")
		p.storage.Set("port", fmt.Sprint(port))
		a, err := p.SignIn(source.WithSignInHost(context.Background(), &fakeSignIn{}))
		l.Close()
		if err != nil || !strings.Contains(a.Name, "已被占用") || strings.Contains(a.Name, "address") {
			t.Errorf("%s: %+v, %v", addr, a, err)
		}
	}
}

func TestSignInPromptCleansText(t *testing.T) {
	p := accountPlugin(t, "bidi")
	h := &fakeSignIn{}
	if _, err := p.SignIn(source.WithSignInHost(context.Background(), h)); err != nil {
		t.Fatal(err)
	}
	if len(h.prompts) != 1 || h.prompts[0].Text != "扫码登录 了" {
		t.Fatalf("prompts = %+q", h.prompts)
	}
}

func TestAccountNotCalledWithoutSetup(t *testing.T) {
	dir := writeDir(t, map[string]string{
		"plugin.json": `{"id":"needs","name":"n","kind":"source","version":"0.0.1","apiVersion":1,"main":"index.js","permissions":{"network":["{setting:server}"]},"settings":[{"key":"server","label":"服务器","type":"url","required":true}]}`,
		"index.js": `export function navigation() { return { items: [] }; }
export function collection() { return { items: [] }; } export function media() {} export function play() {}
export function account() { console.log("called"); return null; }
export function signIn() { console.log("called"); return { id: "1", name: "a" }; }
export function signOut() { console.log("called"); }`,
	})
	p, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := source.WithSignInHost(context.Background(), &fakeSignIn{})
	if _, err := p.Account(ctx); code(err) != source.ErrSetup {
		t.Errorf("account: %v", err)
	}
	if _, err := p.SignIn(ctx); code(err) != source.ErrSetup {
		t.Errorf("signIn: %v", err)
	}
	if err := p.SignOut(ctx); code(err) != source.ErrSetup {
		t.Errorf("signOut: %v", err)
	}
	if strings.Contains(p.Logs().Text(), "called") {
		t.Error("a function ran")
	}
}
