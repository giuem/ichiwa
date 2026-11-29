package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// AnyHost is the entry of permissions.network that lets a plugin reach
// any public host (§4). It stands alone.
const AnyHost = "*"

// settingEntry is the entry of permissions.network for the server the
// user filled in a setting: {setting:<key>}.
var settingEntry = regexp.MustCompile(`^\{setting:([a-zA-Z][a-zA-Z0-9_]{0,31})\}$`)

// SettingKey is the key of a {setting:<key>} entry, and whether e is one.
func SettingKey(e string) (string, bool) {
	m := settingEntry.FindStringSubmatch(e)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// ValidEntry checks one entry of permissions.network (§4): a host
// ValidPattern accepts, AnyHost, or {setting:<key>}. That AnyHost
// stands alone and that a key names a setting of type url are the
// manifest's to check.
func ValidEntry(e string) error {
	if e == AnyHost {
		return nil
	}
	if _, ok := SettingKey(e); ok {
		return nil
	}
	if strings.HasPrefix(strings.TrimSpace(e), "{") {
		return fmt.Errorf("%q 不是 {setting:<key>}", e)
	}
	return ValidPattern(e)
}

// Server is the origin of a server the user filled in a setting: the one
// scheme, host and port a {setting:<key>} entry lets a plugin reach,
// even on this machine or its network (§11).
type Server struct {
	Scheme string // http or https
	Host   string // lower case, without brackets
	Port   string // the scheme's default when the URL has none
}

// ParseServer reads the URL of a setting as a Server: an absolute http
// or https URL without user info. Its path does not matter.
func ParseServer(raw string) (Server, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Server{}, errors.New("不是有效的地址")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return Server{}, errors.New("地址要以 http:// 或 https:// 开头")
	}
	if u.User != nil {
		return Server{}, errors.New("地址里不能带用户名和密码")
	}
	if u.Opaque != "" {
		return Server{}, errors.New("不是有效的地址")
	}
	host := u.Hostname()
	if host == "" || !IsASCII(host) || strings.ContainsAny(host, "%") {
		return Server{}, errors.New("地址里没有有效的主机名")
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return Server{}, errors.New("端口不对")
	}
	return Server{Scheme: scheme, Host: normalizeHost(host), Port: strconv.FormatUint(n, 10)}, nil
}

// String is the server's origin.
func (s Server) String() string {
	return s.Scheme + "://" + net.JoinHostPort(s.Host, s.Port)
}

// Matches reports whether u is on the server: the same scheme, host and
// port.
func (s Server) Matches(u *url.URL) bool {
	if u == nil || s.Host == "" {
		return false
	}
	o, err := ParseServer(u.Scheme + "://" + u.Host)
	return err == nil && o == s
}

// Policy is where the requests of a plugin may go (§11): the hosts it
// declared, any public host for AnyHost, and the servers the user filled
// in its settings. The zero Policy reaches nothing.
type Policy struct {
	Hosts   Hosts
	Any     bool
	Servers []Server
}

// AllowsURL reports whether u is an http or https URL without user info
// that the policy reaches.
func (p Policy) AllowsURL(u *url.URL) bool {
	if u == nil || u.User != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if _, ok := p.ServerOf(u); ok {
		return true
	}
	if p.Any {
		host := normalizeHost(u.Hostname())
		// A name that is not ASCII, as for Hosts; the guard refuses
		// what a name or an address points at inside.
		return host != "" && IsASCII(host) && !strings.ContainsAny(host, "%")
	}
	return p.Hosts.AllowsURL(u)
}

// ServerOf is the server u is on, and whether it is on one.
func (p Policy) ServerOf(u *url.URL) (Server, bool) {
	for _, s := range p.Servers {
		if s.Matches(u) {
			return s, true
		}
	}
	return Server{}, false
}

// serverBlocked reports whether a server the user filled in must not be
// reached at ip even so: link-local, the cloud metadata addresses
// (serverMetadata), whatever form an address takes, and nothing that is
// not one host.
func serverBlocked(ip netip.Addr) bool {
	if !ip.IsValid() {
		return true
	}
	ip = ip.WithZone("").Unmap()
	if v4, ok := embeddedV4(ip); ok {
		return serverBlocked(v4)
	}
	if ip.IsLoopback() {
		return false
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, p := range serverBlockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return serverMetadata(ip)
}

// serverMetadata reports whether ip is, or carries, a cloud's metadata
// address: a name that resolves to one is refused whole, whatever else
// it resolves to.
func serverMetadata(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	// A zone (fd00:ec2::254%en0) does not change the address; a prefix
	// contains no address with one.
	ip = ip.WithZone("").Unmap()
	if v4, ok := embeddedV4(ip); ok {
		return serverMetadata(v4)
	}
	for _, p := range metadataPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// embeddedV4 is the IPv4 address an IPv6 address carries and reaches:
// NAT64, 6to4, IPv4-compatible and IPv4-translated.
func embeddedV4(ip netip.Addr) (netip.Addr, bool) {
	if !ip.Is6() {
		return netip.Addr{}, false
	}
	b := ip.As16()
	switch {
	case nat64.Contains(ip), ipv4Compatible.Contains(ip) && !ip.IsLoopback() && !ip.IsUnspecified(), ipv4Translated.Contains(ip):
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	case sixToFour.Contains(ip):
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	}
	return netip.Addr{}, false
}

var (
	ipv4Compatible = netip.MustParsePrefix("::/96")
	ipv4Translated = netip.MustParsePrefix("::ffff:0:0:0/96")
	// serverBlockedPrefixes are what a user's server may never be
	// besides link-local and the metadata addresses: "this network",
	// the broadcast address, and the local-use NAT64 prefix, whose
	// mapping of an IPv4 address is the network's to choose.
	serverBlockedPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("255.255.255.255/32"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
	}
	// metadataPrefixes are the clouds' metadata addresses.
	metadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.169.254/32"), // most clouds
		netip.MustParsePrefix("169.254.170.2/32"),   // AWS ECS
		netip.MustParsePrefix("169.254.170.23/32"),  // AWS EKS Pod Identity
		netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud
		netip.MustParsePrefix("168.63.129.16/32"),   // Azure
		netip.MustParsePrefix("192.0.0.192/32"),     // Oracle Cloud
		netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS
		netip.MustParsePrefix("fd00:ec2::23/128"),   // AWS EKS Pod Identity
		netip.MustParsePrefix("fd20:ce::254/128"),   // Google Cloud
		netip.MustParsePrefix("fd00:42::42/128"),    // Scaleway
		netip.MustParsePrefix("64:ff9b:1::/48"),     // may carry any of them
	}
)

// serverDial dials s only: any other address is refused. s's host may
// resolve to this machine or its network; of the addresses it resolves
// to, those serverBlocked refuses (a .local name's fe80:: beside its
// private one) are left out, and a name with none left, or with a
// metadata address among them, is refused.
func (g *Guard) serverDial(s Server) func(ctx context.Context, network, addr string) (net.Conn, error) {
	want := net.JoinHostPort(s.Host, s.Port)
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(net.JoinHostPort(normalizeHost(host), port), want) {
			return nil, denied("%s 不是设置里的服务器", host)
		}
		var addrs []netip.Addr
		if ip, err := netip.ParseAddr(s.Host); err == nil {
			addrs = []netip.Addr{ip}
		} else {
			addrs, err = g.lookup(ctx, s.Host)
			if err != nil {
				return nil, err
			}
			if len(addrs) == 0 {
				return nil, &net.DNSError{Err: "no such host", Name: s.Host, IsNotFound: true}
			}
		}
		var ok []netip.Addr
		for _, ip := range addrs {
			if serverMetadata(ip) {
				return nil, denied("%s 指向不能访问的地址", s.Host)
			}
			if !serverBlocked(ip) {
				ok = append(ok, ip)
			}
		}
		if len(ok) == 0 {
			return nil, denied("%s 指向不能访问的地址", s.Host)
		}
		dial := (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext
		if g != nil && g.Dial != nil {
			dial = g.Dial
		}
		var lastErr error
		for _, ip := range ok {
			c, err := dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err == nil {
				return c, nil
			}
			lastErr = err
			if ctx.Err() != nil {
				break
			}
		}
		return nil, lastErr
	}
}

// ServerTransport is the transport for requests to the user's server s:
// it dials s only, with the check of serverDial, and keeps its
// connections apart from those of every other host and server, so that
// a connection to this machine's network is never reused for a request
// the guard would refuse.
func (g *Guard) ServerTransport(s Server) *http.Transport {
	g.mu.Lock()
	defer g.mu.Unlock()
	if t, ok := g.servers[s]; ok {
		return t
	}
	if g.servers == nil {
		g.servers = map[Server]*http.Transport{}
	}
	// Servers a plugin no longer names are let go.
	if len(g.servers) >= maxServerTransports {
		for k, t := range g.servers {
			t.CloseIdleConnections()
			delete(g.servers, k)
		}
	}
	t := g.Transport()
	t.DialContext = g.serverDial(s)
	g.servers[s] = t
	return t
}

const maxServerTransports = 32

// Transport returns a RoundTripper for the requests of a plugin under p:
// those to one of p's servers go through the server's own transport, the
// others through base, a transport of the guard. It does not check
// that a request is allowed: the caller does, and checks each redirect
// with CheckRedirect(p.AllowsURL). headers, when not nil, adds headers
// to each request on the host the first request went to (§11): those
// the request has already win, and none go after a redirect to another
// host or from https to http.
func (p Policy) Transport(g *Guard, base http.RoundTripper, headers func(*url.URL) map[string]string) http.RoundTripper {
	return &policyTransport{p: p, g: g, base: base, headers: headers}
}

type policyTransport struct {
	p       Policy
	g       *Guard
	base    http.RoundTripper
	headers func(*url.URL) map[string]string
}

func (t *policyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	orig := req
	first := chainFirst(req)
	onFirst := onFirstHost(req)
	// On a redirect, http.Client sets a Referer of the request before
	// unless the caller set one. That one goes on another host, carrying
	// what the URL before held, and on the first host it gives way to
	// the headers' (the manifest's), which a Referer the request has
	// would otherwise keep out.
	autoRef := first != req && first.Header.Get("Referer") == "" && req.Header.Get("Referer") != ""
	if autoRef && !onFirst {
		req = req.Clone(req.Context())
		req.Header.Del("Referer")
	}
	if t.headers != nil && onFirst {
		if h := t.headers(req.URL); len(h) > 0 {
			req = req.Clone(req.Context())
			for k, v := range h {
				k = http.CanonicalHeaderKey(k)
				if _, has := req.Header[k]; !has || autoRef && k == "Referer" {
					req.Header.Set(k, v)
				}
			}
		}
	}
	rt := t.base
	if s, ok := t.p.ServerOf(req.URL); ok {
		rt = t.g.ServerTransport(s)
	}
	resp, err := rt.RoundTrip(req)
	if resp != nil {
		// A redirect's request links back to this one as it was made,
		// for onFirstHost.
		resp.Request = orig
	}
	return resp, err
}

// chainFirst is the first request of req's chain of redirects, as its
// caller made it.
func chainFirst(req *http.Request) *http.Request {
	for req.Response != nil && req.Response.Request != nil {
		req = req.Response.Request
	}
	return req
}

// onFirstHost reports whether req is the first request of its chain of
// redirects, or one on the first request's host with no step from https
// to http on the way.
func onFirstHost(req *http.Request) bool {
	first := req
	var via []*http.Request
	for first.Response != nil && first.Response.Request != nil {
		first = first.Response.Request
		via = append(via, first)
	}
	if first == req {
		return true
	}
	for i, j := 0, len(via)-1; i < j; i, j = i+1, j-1 {
		via[i], via[j] = via[j], via[i]
	}
	return sameHost(first.URL, req.URL, via) && !downgraded(req.URL, via)
}
