package plugin

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync/atomic"

	"golang.org/x/net/publicsuffix"

	"github.com/giuem/ichiwa/internal/netguard"
)

// MaxFetches is how many requests one call has in flight at once; more
// wait their turn. MaxCallFetches is how many it makes in all, redirects
// included; more fail.
const (
	MaxFetches     = 16
	MaxCallFetches = 256
)

func newJar() *cookiejar.Jar {
	jar, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	return jar
}

// callTransport sends one call's fetches: only to the plugin's hosts,
// through the guard's transport, with the plugin's cookies (§11). It
// notes a network failure, so that a call that fails after one is
// reported as a network error rather than the plugin's.
type callTransport struct {
	// slots bounds the requests of one call in flight at once, and sent
	// counts them all.
	slots  chan struct{}
	sent   atomic.Int32
	policy netguard.Policy
	jar    *cookiejar.Jar
	base   http.RoundTripper
	failed *atomic.Bool
	logs   *Logs
}

func (t *callTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.policy.AllowsURL(req.URL) {
		return nil, fmt.Errorf("%w: 插件没有声明 %s", netguard.ErrDenied, req.URL.Hostname())
	}
	if n := t.sent.Add(1); n > MaxCallFetches {
		if n == MaxCallFetches+1 {
			t.logs.Hostf("拒绝请求 %s：这次调用已经发了 %d 个请求", netguard.Redact(req.URL), MaxCallFetches)
		}
		return nil, fmt.Errorf("%w: 一次调用最多发 %d 个请求", netguard.ErrDenied, MaxCallFetches)
	}
	select {
	case t.slots <- struct{}{}:
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	defer func() { <-t.slots }()
	orig := req
	if ownsCookies(req) {
		// The plugin manages its cookies, even with an empty header,
		// which goes unsent (§11).
		if v := req.Header.Values("Cookie"); len(v) > 0 && strings.Join(v, "") == "" {
			req = req.Clone(req.Context())
			req.Header.Del("Cookie")
		}
	} else if cookies := t.jar.Cookies(req.URL); len(cookies) > 0 {
		req = req.Clone(req.Context())
		for _, c := range cookies {
			req.AddCookie(c)
		}
	}
	resp, err := t.base.RoundTrip(req)
	if resp != nil {
		// A redirect's request links back to this one as the plugin
		// made it, for ownsCookies.
		resp.Request = orig
	}
	if err != nil {
		if errors.Is(err, netguard.ErrDenied) {
			t.logs.Hostf("拒绝请求 %s：%v", netguard.Redact(req.URL), err)
		} else if req.Context().Err() == nil {
			t.failed.Store(true)
		}
		return nil, err
	}
	if rc := resp.Cookies(); len(rc) > 0 {
		t.jar.SetCookies(req.URL, rc)
	}
	return resp, nil
}

// ownsCookies tells whether the plugin set a Cookie header, even an empty
// one, on the fetch req comes from: on req itself, or, for a redirect, on
// the first request, as the header goes on a redirect to another host.
func ownsCookies(req *http.Request) bool {
	first := req
	for first.Response != nil && first.Response.Request != nil {
		first = first.Response.Request
	}
	_, own := first.Header["Cookie"]
	return own
}

// allowRequest is webapi's Allow hook: every request and redirect must go
// to a declared host over http or https, and a Host header the plugin set
// must name the same host.
func allowRequest(policy netguard.Policy, logs *Logs) func(*http.Request) error {
	return func(req *http.Request) error {
		if !policy.AllowsURL(req.URL) {
			logs.Hostf("拒绝请求 %s：插件没有声明这个地址", netguard.Redact(req.URL))
			return fmt.Errorf("%w: 插件没有声明 %s", netguard.ErrDenied, req.URL.Hostname())
		}
		if req.Host != "" && !strings.EqualFold(req.Host, req.URL.Host) {
			return fmt.Errorf("%w: Host 请求头和地址不一致", netguard.ErrDenied)
		}
		return nil
	}
}

func (p *Plugin) client(policy netguard.Policy, failed *atomic.Bool) *http.Client {
	return &http.Client{
		Transport: &callTransport{
			slots:  make(chan struct{}, MaxFetches),
			policy: policy,
			jar:    p.jar,
			base:   policy.Transport(p.guard, p.transport, nil),
			failed: failed,
			logs:   p.logs,
		},
		CheckRedirect: netguard.CheckRedirect(policy.AllowsURL),
	}
}

// policyOf is where the requests of the plugin of manifest m may go now.
func (p *Plugin) policyOf(m *Manifest) netguard.Policy {
	return m.Policy(func(key string) string { return p.settingOf(m, key) })
}

// Policy is where the plugin's requests, and those for its images and
// media, may go now: it changes with its settings.
func (p *Plugin) Policy() netguard.Policy { return p.policyOf(p.Manifest()) }

// RequestHeaders are the headers of the manifest's requestHeaders for a
// request of kind (KindImage or KindMedia) for u, with the values of the
// plugin's settings and host.storage now (§11).
func (p *Plugin) RequestHeaders(u *url.URL, kind string) map[string]string {
	m := p.Manifest()
	return requestHeaders(m.RequestHeaders, u, kind,
		func(key string) string { return p.settingOf(m, key) },
		func(key string) string { v, _ := p.storage.Get(key); return v })
}

// HeadersFor is RequestHeaders for one kind, as a transport takes them.
func (p *Plugin) HeadersFor(kind string) func(*url.URL) map[string]string {
	return func(u *url.URL) map[string]string { return p.RequestHeaders(u, kind) }
}

// ImageClient downloads the plugin's images (§11): where its policy
// allows only, every redirect checked, through the guard, with the
// headers of its requestHeaders for images and without its cookies.
func (p *Plugin) ImageClient() *http.Client {
	policy := p.Policy()
	return &http.Client{
		Transport:     policy.Transport(p.guard, p.transport, p.HeadersFor(KindImage)),
		CheckRedirect: netguard.CheckRedirect(policy.AllowsURL),
	}
}
