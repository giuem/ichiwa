package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/giuem/ichiwa/internal/netguard"
)

// Kinds of the host's requests a request header rule applies to (§11).
const (
	KindImage = "image"
	KindMedia = "media"
)

// HeaderRule is an item of the manifest's requestHeaders: headers the host
// adds to its requests for the plugin's images and media on some hosts.
type HeaderRule struct {
	// Hosts are exact names, "*.example.com" or {setting:<key>}.
	Hosts []string
	Kinds []string
	// Headers keep the order of the manifest's object for nothing:
	// within a rule each name is once.
	Headers []Header
}

// Header is a request header of a rule; its value may hold
// {setting:<key>} and {storage:<key>}.
type Header struct{ Name, Value string }

// Limits of requestHeaders (§4).
const (
	maxHeaderRules = 16
	maxRuleHeaders = 16
	// maxSentHeader bounds a value once its placeholders are filled in.
	maxSentHeader = 8 << 10
)

var (
	headerName  = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	placeholder = regexp.MustCompile(`\{(setting|storage):([^{}]*)\}`)
)

// allowedHeader reports whether a rule may set the header name (§11).
func allowedHeader(name string) bool {
	switch strings.ToLower(name) {
	case "referer", "origin", "user-agent", "cookie", "authorization":
		return true
	}
	return len(name) > 2 && strings.EqualFold(name[:2], "x-")
}

// credentialHeader reports whether name carries credentials: an update
// that adds a host it goes to asks the user (§13).
func credentialHeader(name string) bool {
	n := strings.ToLower(name)
	return n == "cookie" || n == "authorization"
}

// parseRequestHeaders reads requestHeaders against the manifest's network
// entries and settings.
func parseRequestHeaders(raw json.RawMessage, network []string, settings []Setting) ([]HeaderRule, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, errors.New("requestHeaders 必须是数组")
	}
	if len(items) > maxHeaderRules {
		return nil, fmt.Errorf("requestHeaders 最多 %d 项", maxHeaderRules)
	}
	var out []HeaderRule
	for i, item := range items {
		r, keep, err := parseHeaderRule(item, network, settings)
		if err != nil {
			return nil, fmt.Errorf("requestHeaders 第 %d 项：%w", i+1, err)
		}
		if keep {
			out = append(out, r)
		}
	}
	return out, nil
}

// parseHeaderRule reads one rule; keep is false for a rule dropped whole,
// as one with a line break in a value (§11).
func parseHeaderRule(item json.RawMessage, network []string, settings []Setting) (r HeaderRule, keep bool, err error) {
	var raw struct {
		Hosts   json.RawMessage `json:"hosts"`
		Kinds   json.RawMessage `json:"kinds"`
		Headers json.RawMessage `json:"headers"`
	}
	trimmed := bytes.TrimSpace(item)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return r, false, errors.New("不是对象")
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return r, false, errors.New("格式错误")
	}
	var hosts []string
	if json.Unmarshal(raw.Hosts, &hosts) != nil || len(hosts) == 0 {
		return r, false, errors.New("hosts 必须是非空的字符串数组")
	}
	if len(hosts) > maxHosts {
		return r, false, fmt.Errorf("hosts 最多 %d 项", maxHosts)
	}
	for _, h := range hosts {
		if h == netguard.AnyHost {
			return r, false, errors.New("hosts 不能写 *")
		}
		if err := netguard.ValidEntry(h); err != nil {
			return r, false, fmt.Errorf("hosts：%w", err)
		}
		if !covered(h, network, true) {
			return r, false, fmt.Errorf("hosts 的 %q 不在 permissions.network 里", h)
		}
		if !slices.Contains(r.Hosts, h) {
			r.Hosts = append(r.Hosts, h)
		}
	}
	r.Kinds = []string{KindImage, KindMedia}
	if len(raw.Kinds) > 0 && string(bytes.TrimSpace(raw.Kinds)) != "null" {
		var kinds []string
		if json.Unmarshal(raw.Kinds, &kinds) != nil {
			return r, false, errors.New("kinds 必须是字符串数组")
		}
		r.Kinds = nil
		for _, k := range kinds {
			// A kind this host does not know is for a later one.
			if (k == KindImage || k == KindMedia) && !slices.Contains(r.Kinds, k) {
				r.Kinds = append(r.Kinds, k)
			}
		}
		if len(r.Kinds) == 0 {
			return r, false, nil
		}
	}
	var headers map[string]string
	if json.Unmarshal(raw.Headers, &headers) != nil || len(headers) == 0 {
		return r, false, errors.New("headers 必须是非空的字符串到字符串的对象")
	}
	if len(headers) > maxRuleHeaders {
		return r, false, fmt.Errorf("headers 最多 %d 个", maxRuleHeaders)
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	slices.Sort(names)
	seen := map[string]bool{}
	for _, k := range names {
		v := headers[k]
		name := strings.TrimSpace(k)
		if !headerName.MatchString(name) || !allowedHeader(name) {
			return r, false, fmt.Errorf("不允许请求头 %q，只能用 Referer、Origin、User-Agent、Cookie、Authorization 和 X- 开头的", k)
		}
		canon := http.CanonicalHeaderKey(name)
		if seen[canon] {
			return r, false, fmt.Errorf("请求头 %q 重复", k)
		}
		seen[canon] = true
		if len(v) > maxHeaderValue {
			return r, false, fmt.Errorf("请求头 %q 的值太长", k)
		}
		if strings.ContainsAny(v, "\r\n") {
			return r, false, nil
		}
		if !singleLine(v) {
			return r, false, fmt.Errorf("请求头 %q 的值有控制字符", k)
		}
		for _, m := range placeholder.FindAllStringSubmatch(v, -1) {
			if m[1] == "setting" {
				if _, ok := settingIn(settings, m[2]); !ok {
					return r, false, fmt.Errorf("请求头 %q 用到的设置 %q 不在 settings 里", k, m[2])
				}
			} else if m[2] == "" {
				return r, false, fmt.Errorf("请求头 %q 的 {storage:} 没有 key", k)
			}
		}
		r.Headers = append(r.Headers, Header{Name: canon, Value: strings.TrimSpace(v)})
	}
	return r, true, nil
}

func settingIn(settings []Setting, key string) (Setting, bool) {
	for _, s := range settings {
		if s.Key == key {
			return s, true
		}
	}
	return Setting{}, false
}

// legacyImageRule is the rule images.headers stands for: its headers on
// images from every domain of the network (§4). nil when there are none.
func legacyImageRule(raw json.RawMessage, network []string) (*HeaderRule, error) {
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil, nil
	}
	var images struct {
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(raw, &images); err != nil {
		return nil, errors.New("images.headers 必须是字符串到字符串的对象")
	}
	r := &HeaderRule{Kinds: []string{KindImage}}
	for _, h := range network {
		if h != netguard.AnyHost {
			if _, ok := netguard.SettingKey(h); !ok {
				r.Hosts = append(r.Hosts, h)
			}
		}
	}
	names := make([]string, 0, len(images.Headers))
	for k := range images.Headers {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		v := images.Headers[k]
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "referer", "user-agent", "origin":
		default:
			return nil, fmt.Errorf("images.headers 不允许 %q，只能用 Referer、User-Agent、Origin", k)
		}
		if len(v) > maxHeaderValue {
			return nil, fmt.Errorf("images.headers 的 %q 太长", k)
		}
		if strings.ContainsAny(k+v, "\r\n") {
			return nil, fmt.Errorf("images.headers 的 %q 含有换行", k)
		}
		// Taken literally, as before placeholders were.
		r.Headers = append(r.Headers, Header{Name: http.CanonicalHeaderKey(strings.TrimSpace(k)), Value: strings.TrimSpace(v)})
	}
	if len(r.Headers) == 0 || len(r.Hosts) == 0 {
		return nil, nil
	}
	return r, nil
}

// covered reports whether the entry e of permissions.network, or of a
// rule's hosts, is within list: in it, under one of its wildcards, or,
// when anyCovers, any host for AnyHost. A {setting:<key>} entry is
// covered only by itself.
func covered(e string, list []string, anyCovers bool) bool {
	if slices.Contains(list, e) {
		return true
	}
	if _, ok := netguard.SettingKey(e); ok || e == netguard.AnyHost {
		return false
	}
	if anyCovers && slices.Contains(list, netguard.AnyHost) {
		return true
	}
	host, wildcard := strings.CutPrefix(e, "*.")
	for _, l := range list {
		rest, ok := strings.CutPrefix(l, "*.")
		if !ok {
			continue
		}
		if strings.HasSuffix(host, "."+rest) || wildcard && host == rest {
			return true
		}
	}
	return false
}

// matches reports whether the rule applies to a request of kind for u,
// with settings the values of the plugin's settings now.
func (r *HeaderRule) matches(u *url.URL, kind string, setting func(string) string) bool {
	if !slices.Contains(r.Kinds, kind) {
		return false
	}
	for _, h := range r.Hosts {
		if key, ok := netguard.SettingKey(h); ok {
			if s, err := netguard.ParseServer(setting(key)); err == nil && s.Matches(u) {
				return true
			}
			continue
		}
		if netguard.Hosts([]string{h}).AllowsURL(u) {
			return true
		}
	}
	return false
}

// fill fills in the placeholders of v, and tells whether each had a
// value and the result is fit to send.
func fill(v string, setting, storage func(string) string) (string, bool) {
	ok := true
	out := placeholder.ReplaceAllStringFunc(v, func(m string) string {
		sm := placeholder.FindStringSubmatch(m)
		var val string
		if sm[1] == "setting" {
			val = setting(sm[2])
		} else {
			val = storage(sm[2])
		}
		if val == "" {
			ok = false
		}
		return val
	})
	if !ok || len(out) > maxSentHeader || !singleLine(out) {
		return "", false
	}
	return strings.TrimSpace(out), true
}

// requestHeaders are the headers of rules for a request of kind for u:
// those of every rule that applies, in the manifest's order, a later
// one's winning a name both have (§11). A header whose placeholder has
// no value is left out.
func requestHeaders(rules []HeaderRule, u *url.URL, kind string, setting, storage func(string) string) map[string]string {
	var out map[string]string
	for i := range rules {
		r := &rules[i]
		if !r.matches(u, kind, setting) {
			continue
		}
		for _, h := range r.Headers {
			v, ok := fill(h.Value, setting, storage)
			if !ok {
				continue
			}
			if out == nil {
				out = map[string]string{}
			}
			out[h.Name] = v
		}
	}
	return out
}

// credentialHosts are the hosts the rules send a Cookie or an
// Authorization header to.
func credentialHosts(rules []HeaderRule) []string {
	var out []string
	for _, r := range rules {
		cred := slices.ContainsFunc(r.Headers, func(h Header) bool { return credentialHeader(h.Name) })
		if !cred {
			continue
		}
		for _, h := range r.Hosts {
			if !slices.Contains(out, h) {
				out = append(out, h)
			}
		}
	}
	return out
}
