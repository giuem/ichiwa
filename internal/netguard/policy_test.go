package netguard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestValidEntry(t *testing.T) {
	for _, e := range []string{"*", "{setting:server}", "{setting:a_1}", "api.example.com", "*.example.com"} {
		if err := ValidEntry(e); err != nil {
			t.Errorf("%q: %v", e, err)
		}
	}
	for _, e := range []string{"", "**", "*.com", "{setting:}", "{setting:1a}", "{setting:a-b}", "{storage:x}", "{setting:server", "{ setting:server}",
		"{setting:" + strings.Repeat("a", 33) + "}", "127.0.0.1", "localhost", "{setting:server}.example.com"} {
		if err := ValidEntry(e); err == nil {
			t.Errorf("%q accepted", e)
		}
	}
	if k, ok := SettingKey("{setting:server}"); !ok || k != "server" {
		t.Errorf("SettingKey = %q, %v", k, ok)
	}
}

func TestParseServer(t *testing.T) {
	for raw, want := range map[string]string{
		"http://192.168.1.10:8096":        "http://192.168.1.10:8096",
		"https://NAS.local/emby/":         "https://nas.local:443",
		"http://localhost":                "http://localhost:80",
		"http://[fd00::1]:8080/x":         "http://[fd00::1]:8080",
		"https://media.example.com:08443": "https://media.example.com:8443",
	} {
		s, err := ParseServer(raw)
		if err != nil || s.String() != want {
			t.Errorf("ParseServer(%q) = %v, %v; want %s", raw, s, err, want)
		}
	}
	for _, raw := range []string{"", "nas.local", "ftp://nas.local", "http://u:p@nas.local", "http://", "http://nas.local:0",
		"http://nas.local:99999", "http://bücher.example", "mailto:a@b", "http://%31%32%37.0.0.1/"} {
		if s, err := ParseServer(raw); err == nil {
			t.Errorf("ParseServer(%q) = %v", raw, s)
		}
	}
}

func TestPolicyAllowsURL(t *testing.T) {
	nas, _ := ParseServer("http://192.168.1.10:8096")
	p := Policy{Hosts: Hosts{"api.example.com"}, Servers: []Server{nas}}
	for raw, want := range map[string]bool{
		"https://api.example.com/x":         true,
		"http://192.168.1.10:8096/items":    true,
		"http://192.168.1.10:8097/items":    false, // another port
		"https://192.168.1.10:8096/items":   false, // another scheme
		"http://192.168.1.10/items":         false, // the default port is another
		"http://192.168.1.11:8096/":         false,
		"http://u:p@192.168.1.10:8096/":     false,
		"https://other.example.com/":        false,
		"ftp://192.168.1.10:8096/":          false,
		"http://[::ffff:192.168.1.10]:8096": false, // the same address written otherwise is not the server
	} {
		u, _ := url.Parse(raw)
		if got := p.AllowsURL(u); got != want {
			t.Errorf("AllowsURL(%q) = %v", raw, got)
		}
	}
	any := Policy{Any: true}
	for raw, want := range map[string]bool{
		"https://anything.example/": true,
		"http://1.1.1.1/":           true, // the guard refuses what is inside
		"https://bücher.example":    false,
		"file:///etc/passwd":        false,
		"https://u:p@a.example/":    false,
	} {
		u, _ := url.Parse(raw)
		if got := any.AllowsURL(u); got != want {
			t.Errorf("any: AllowsURL(%q) = %v", raw, got)
		}
	}
	if (Policy{}).AllowsURL(&url.URL{Scheme: "https", Host: "a.example"}) {
		t.Error("the zero policy reaches a host")
	}
}

func TestServerBlocked(t *testing.T) {
	for _, s := range []string{"169.254.169.254", "169.254.1.1", "100.100.100.200", "168.63.129.16", "fd00:ec2::254", "fe80::1",
		"::ffff:169.254.169.254", "64:ff9b::a9fe:a9fe", "2002:a9fe:a9fe::1", "::a9fe:a9fe", "0.0.0.0", "::", "224.0.0.1", "ff02::1", "255.255.255.255",
		"192.0.0.192", "fd20:ce::254", "fd00:ec2::23", "fd00:42::42", "64:ff9b:1::a9fe:a9fe", "64:ff9b:1::c0a8:10a",
		"64:ff9b::c000:c0", "::ffff:192.0.0.192", "169.254.170.23", "64:ff9b:1::1%en0", "fd00:ec2::254%en0"} {
		if !serverBlocked(netip.MustParseAddr(s)) {
			t.Errorf("%s is not blocked for a server", s)
		}
	}
	for _, s := range []string{"127.0.0.1", "::1", "192.168.1.10", "10.0.0.2", "172.16.5.4", "100.64.0.1", "fd12::1", "1.1.1.1"} {
		if serverBlocked(netip.MustParseAddr(s)) {
			t.Errorf("%s is blocked for a server", s)
		}
	}
}

// The user's server is reached on loopback; the same address under
// another policy entry, or after a redirect, is not.
func TestPolicyTransportServer(t *testing.T) {
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to":
			http.Redirect(w, r, r.URL.Query().Get("u"), http.StatusFound)
		default:
			fmt.Fprintf(w, "nas auth=%s x=%s", r.Header.Get("Authorization"), r.Header.Get("X-Token"))
		}
	}))
	defer inside.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "other secrets")
	}))
	defer other.Close()
	nas, err := ParseServer(inside.URL)
	if err != nil {
		t.Fatal(err)
	}
	g := &Guard{Lookup: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}}
	p := Policy{Any: true, Servers: []Server{nas}}
	headers := func(u *url.URL) map[string]string {
		if nas.Matches(u) {
			return map[string]string{"Authorization": "Bearer t0ken", "X-Token": "x"}
		}
		return nil
	}
	c := &http.Client{Transport: p.Transport(g, g.Transport(), headers), CheckRedirect: CheckRedirect(p.AllowsURL)}
	get := func(u string, h map[string]string) (string, error) {
		req, _ := http.NewRequest("GET", u, nil)
		for k, v := range h {
			req.Header.Set(k, v)
		}
		resp, err := c.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), nil
	}
	body, err := get(inside.URL+"/x", nil)
	if err != nil || body != "nas auth=Bearer t0ken x=x" {
		t.Fatalf("server = %q, %v", body, err)
	}
	// The request's own header wins.
	if body, _ := get(inside.URL+"/x", map[string]string{"X-Token": "mine"}); body != "nas auth=Bearer t0ken x=mine" {
		t.Errorf("own header = %q", body)
	}
	// Another server on loopback, by address or by a name under *.
	for _, u := range []string{other.URL, strings.Replace(other.URL, "127.0.0.1", "evil.example", 1)} {
		if body, err := get(u, nil); !errors.Is(err, ErrDenied) {
			t.Errorf("%s reached: %q, %v", u, body, err)
		}
	}
	// A redirect from the server to another address inside is checked
	// by the usual rules.
	if body, err := get(inside.URL+"/to?u="+url.QueryEscape(other.URL), nil); !errors.Is(err, ErrDenied) {
		t.Errorf("redirect inside followed: %q, %v", body, err)
	}
	// Under a name of the server's host, the server's port on another
	// scheme is not the server.
	_, port, _ := net.SplitHostPort(inside.Listener.Addr().String())
	if body, err := get("https://127.0.0.1:"+port+"/", nil); err == nil {
		t.Errorf("another scheme reached the server: %q", body)
	}
}

// A server whose name resolves to a link-local or metadata address is
// refused.
func TestServerTransportRefusesMetadata(t *testing.T) {
	for _, ip := range []string{"169.254.169.254", "fe80::1", "100.100.100.200"} {
		g := &Guard{
			Lookup: func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{netip.MustParseAddr(ip)}, nil },
			Dial: func(context.Context, string, string) (net.Conn, error) {
				t.Fatalf("dialed %s", ip)
				return nil, nil
			},
		}
		s, _ := ParseServer("http://metadata.lan:80")
		c := &http.Client{Transport: g.ServerTransport(s)}
		if _, err := c.Get("http://metadata.lan/latest"); !errors.Is(err, ErrDenied) {
			t.Errorf("%s: %v", ip, err)
		}
	}
	for _, raw := range []string{"http://169.254.169.254", "http://[fe80::1]:80"} {
		s, _ := ParseServer(raw)
		g := &Guard{Dial: func(context.Context, string, string) (net.Conn, error) {
			t.Fatalf("dialed %s", raw)
			return nil, nil
		}}
		c := &http.Client{Transport: g.ServerTransport(s)}
		if _, err := c.Get(raw + "/"); !errors.Is(err, ErrDenied) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	// The server's transport dials the server only.
	s, _ := ParseServer("http://nas.lan:8096")
	g := &Guard{Dial: func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("dialed another address")
		return nil, nil
	}}
	if _, err := g.serverDial(s)(context.Background(), "tcp", "10.0.0.1:8096"); !errors.Is(err, ErrDenied) {
		t.Errorf("another address: %v", err)
	}
}

// The metadata addresses, whatever form or zone they take, refuse a
// name whole; a private address does not.
func TestServerMetadata(t *testing.T) {
	for _, a := range []string{"169.254.169.254", "169.254.170.23", "fd00:ec2::23", "fd00:ec2::254%en0", "fd20:ce::254%1",
		"::ffff:169.254.169.254", "64:ff9b::a9fe:a9fe", "64:ff9b:1::5", "2002:a9fe:a9fe::1"} {
		if !serverMetadata(netip.MustParseAddr(a)) {
			t.Errorf("%s is not a metadata address", a)
		}
	}
	for _, a := range []string{"192.168.1.10", "fe80::1%en0", "fd12::5", "169.254.3.4", "127.0.0.1"} {
		if serverMetadata(netip.MustParseAddr(a)) {
			t.Errorf("%s is a metadata address", a)
		}
	}
}

// A name that resolves to a private address and a link-local one, as a
// .local name does, is dialed at the private one only; one with a
// metadata address among them is refused whole.
func TestServerDialSkipsBlocked(t *testing.T) {
	s, _ := ParseServer("http://nas.local:8096")
	for _, c := range []struct {
		addrs []string
		want  string // the address dialed, "" for refused
	}{
		{[]string{"fe80::1c2:3ff:fe04:506", "192.168.1.10"}, "192.168.1.10:8096"},
		{[]string{"192.168.1.10", "fe80::1"}, "192.168.1.10:8096"},
		{[]string{"fe80::1", "fd12::5"}, "[fd12::5]:8096"},
		{[]string{"fe80::1", "169.254.3.4"}, ""},
		{[]string{"192.168.1.10", "169.254.169.254"}, ""},
		{[]string{"fd12::5", "fd00:ec2::254"}, ""},
	} {
		var dialed []string
		g := &Guard{
			Lookup: func(context.Context, string) ([]netip.Addr, error) {
				var out []netip.Addr
				for _, a := range c.addrs {
					out = append(out, netip.MustParseAddr(a))
				}
				return out, nil
			},
			Dial: func(_ context.Context, _, addr string) (net.Conn, error) {
				dialed = append(dialed, addr)
				a, b := net.Pipe()
				b.Close()
				return a, nil
			},
		}
		conn, err := g.serverDial(s)(context.Background(), "tcp", "nas.local:8096")
		if c.want == "" {
			if !errors.Is(err, ErrDenied) || len(dialed) != 0 {
				t.Errorf("%v: dialed %v, err %v", c.addrs, dialed, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%v: %v", c.addrs, err)
			continue
		}
		conn.Close()
		if len(dialed) != 1 || dialed[0] != c.want {
			t.Errorf("%v: dialed %v, want %s", c.addrs, dialed, c.want)
		}
	}
}

// Request headers go on the first request's host only.
func TestPolicyTransportHeadersStayOnHost(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Host+" "+r.Header.Get("X-Site"))
		if u := r.URL.Query().Get("u"); u != "" {
			http.Redirect(w, r, u, http.StatusFound)
		}
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	ap := netip.MustParseAddrPort(srv.Listener.Addr().String())
	g := &Guard{
		Lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
		Exempt: func(a netip.AddrPort) bool { return a == ap },
	}
	p := Policy{Hosts: Hosts{"a.example", "b.example"}}
	headers := func(u *url.URL) map[string]string { return map[string]string{"X-Site": u.Hostname()} }
	c := &http.Client{Transport: p.Transport(g, g.Transport(), headers), CheckRedirect: CheckRedirect(p.AllowsURL)}
	a := "http://a.example:" + port
	b := "http://b.example:" + port
	resp, err := c.Get(a + "/1?u=" + url.QueryEscape(a+"/2?u="+url.QueryEscape(b+"/3?u="+url.QueryEscape(a+"/4"))))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	want := []string{
		"a.example:" + port + " a.example",
		"a.example:" + port + " a.example",
		"b.example:" + port + " ",
		"a.example:" + port + " ", // back on the first host after another
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// On a redirect on the first host, the headers' Referer goes in place of
// the one http.Client sets; on another host, that one goes away. A
// Referer the caller set stays.
func TestPolicyTransportRedirectReferer(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+" "+r.Header.Get("Referer"))
		if u := r.URL.Query().Get("u"); u != "" {
			http.Redirect(w, r, u, http.StatusFound)
		}
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	ap := netip.MustParseAddrPort(srv.Listener.Addr().String())
	g := &Guard{
		Lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
		Exempt: func(a netip.AddrPort) bool { return a == ap },
	}
	p := Policy{Hosts: Hosts{"a.example", "b.example"}}
	headers := func(u *url.URL) map[string]string { return map[string]string{"Referer": "https://site.example/"} }
	c := &http.Client{Transport: p.Transport(g, g.Transport(), headers), CheckRedirect: CheckRedirect(p.AllowsURL)}
	a := "http://a.example:" + port
	b := "http://b.example:" + port
	chain := a + "/1?token=s3cret&u=" + url.QueryEscape(a+"/2?u="+url.QueryEscape(b+"/3"))
	for _, c2 := range []struct {
		ref  string
		want []string
	}{
		{"", []string{"/1 https://site.example/", "/2 https://site.example/", "/3 "}},
		{"https://mine.example/", []string{"/1 https://mine.example/", "/2 https://mine.example/", "/3 https://mine.example/"}},
	} {
		got = nil
		req, _ := http.NewRequest(http.MethodGet, chain, nil)
		if c2.ref != "" {
			req.Header.Set("Referer", c2.ref)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if strings.Join(got, "|") != strings.Join(c2.want, "|") {
			t.Errorf("Referer %q: got %q\nwant %q", c2.ref, got, c2.want)
		}
	}
}
