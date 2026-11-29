package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/giuem/ichiwa/internal/netguard"
	"github.com/giuem/ichiwa/internal/source"
)

// rawManifest is a manifest of the fields given, as JSON, over the
// least a manifest needs.
func rawManifest(fields map[string]string) []byte {
	m := map[string]string{
		"id": `"x"`, "name": `"x"`, "kind": `"source"`, "version": `"1.0.0"`, "apiVersion": `1`, "main": `"index.js"`,
	}
	for k, v := range fields {
		m[k] = v
	}
	var parts []string
	for k, v := range m {
		parts = append(parts, `"`+k+`":`+v)
	}
	return []byte("{" + strings.Join(parts, ",") + "}")
}

const serverSetting = `[{"key":"server","label":"服务器","type":"url","required":true}]`

func TestManifestSettings(t *testing.T) {
	m, err := ParseManifest(rawManifest(map[string]string{"settings": `[
		{"key":"server","label":"服务器地址","type":"url","placeholder":"http://192.168.1.10:8096","required":true,"help":"一句说明","link":"https://example.com/key"},
		{"key":"pw","label":"密码","type":"password"},
		{"key":"on","label":"开关","type":"boolean"},
		{"key":"q","label":"清晰度","type":"select","options":[{"value":"","label":"自动"},{"value":"720","label":"720P"}]},
		{"key":"weird","label":"未来的类型","type":"color"},
		{"key":"badSelect","label":"坏的选项","type":"select","options":[{"value":"a","label":"同名"},{"value":"b","label":"同名"}]},
		{"key":"noOptions","label":"没有选项","type":"select"},
		{"key":"spaced","label":"值带空格","type":"select","options":[{"value":" 720","label":"720P"}]},
		{"key":"plain","label":"文字"}
	]`}), "")
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]SettingType{}
	for _, s := range m.Settings {
		types[s.Key] = s.Type
	}
	want := map[string]SettingType{"server": SettingURL, "pw": SettingPassword, "on": SettingBoolean, "q": SettingSelect,
		"weird": SettingText, "badSelect": SettingText, "noOptions": SettingText, "spaced": SettingText, "plain": SettingText}
	for k, v := range want {
		if types[k] != v {
			t.Errorf("%s: type %q, want %q", k, types[k], v)
		}
	}
	if s, _ := m.SettingByKey("server"); !s.Required || s.Link != "https://example.com/key" || s.Help != "一句说明" {
		t.Errorf("server = %+v", s)
	}
	many := make([]string, 17)
	for i := range many {
		many[i] = fmt.Sprintf(`{"key":"k%d","label":"x"}`, i)
	}
	for _, bad := range []string{
		`{}`,
		`[{"label":"x"}]`,
		`[{"key":"1a","label":"x"}]`,
		`[{"key":"a-b","label":"x"}]`,
		`[{"key":"` + strings.Repeat("a", 33) + `","label":"x"}]`,
		`[{"key":"a","label":"x"},{"key":"a","label":"y"}]`,
		`[{"key":"a"}]`,
		`[{"key":"a","label":""}]`,
		`[{"key":"a","label":"` + strings.Repeat("长", 17) + `"}]`,
		`[{"key":"a","label":"x","help":"` + strings.Repeat("长", 81) + `"}]`,
		`[{"key":"a","label":"x","placeholder":"` + strings.Repeat("长", 41) + `"}]`,
		`[{"key":"a","label":"x","link":"http://example.com/"}]`,
		`[{"key":"a","label":"x","link":"javascript:alert(1)"}]`,
		`[` + strings.Join(many, ",") + `]`,
		`["a"]`,
	} {
		if _, err := ParseManifest(rawManifest(map[string]string{"settings": bad}), ""); err == nil {
			t.Errorf("settings %s accepted", bad)
		}
	}
}

func TestSettingCheckValue(t *testing.T) {
	url := Setting{Key: "s", Label: "地址", Type: SettingURL}
	for in, want := range map[string]string{
		"http://192.168.1.10:8096/":     "http://192.168.1.10:8096",
		" https://nas.local/emby// ":    "https://nas.local/emby",
		"http://localhost:8080/a?b=1":   "http://localhost:8080/a?b=1",
		"":                              "",
		"https://media.example.com:443": "https://media.example.com:443",
	} {
		if got, err := url.CheckValue(in); err != nil || got != want {
			t.Errorf("url %q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"nas.local", "ftp://nas.local", "http://u:p@nas.local", "http://", "http:///x", "http://nas\n.local"} {
		if got, err := url.CheckValue(in); err == nil {
			t.Errorf("url %q accepted as %q", in, got)
		}
	}
	b := Setting{Key: "b", Label: "开关", Type: SettingBoolean}
	if _, err := b.CheckValue("yes"); err == nil {
		t.Error("boolean yes accepted")
	}
	sel := Setting{Key: "q", Label: "清晰度", Type: SettingSelect, Options: []SettingOption{{"", "自动"}, {"720", "720P"}}}
	if v, err := sel.CheckValue("720"); err != nil || v != "720" {
		t.Errorf("select 720 = %q, %v", v, err)
	}
	if _, err := sel.CheckValue("1080"); err == nil {
		t.Error("select 1080 accepted")
	}
	pw := Setting{Key: "pw", Label: "密码", Type: SettingPassword}
	if v, _ := pw.CheckValue(" secret "); v != " secret " {
		t.Errorf("a password lost its spaces: %q", v)
	}
	if _, err := pw.CheckValue("a\nb"); err == nil {
		t.Error("a line break accepted")
	}
	if _, err := pw.CheckValue(strings.Repeat("a", MaxSettingValue+1)); err == nil {
		t.Error("a long value accepted")
	}
}

func TestManifestNetworkEntries(t *testing.T) {
	m, err := ParseManifest(rawManifest(map[string]string{"permissions": `{"network":["*"]}`}), "")
	if err != nil || !m.AnyHost() || len(m.Hosts()) != 0 {
		t.Fatalf("* = %+v, %v", m, err)
	}
	m, err = ParseManifest(rawManifest(map[string]string{
		"permissions": `{"network":["api.example.com","{setting:server}"]}`, "settings": serverSetting,
	}), "")
	if err != nil || m.AnyHost() || !slices.Equal(m.UserServers(), []string{"server"}) || len(m.Hosts()) != 1 {
		t.Fatalf("{setting:server} = %+v, %v", m, err)
	}
	pol := m.Policy(func(string) string { return "" })
	if len(pol.Servers) != 0 {
		t.Error("a server not filled in is reached")
	}
	pol = m.Policy(func(k string) string { return map[string]string{"server": "http://10.0.0.2:8096/x"}[k] })
	if len(pol.Servers) != 1 || pol.Servers[0].String() != "http://10.0.0.2:8096" {
		t.Errorf("servers = %v", pol.Servers)
	}
	for _, bad := range []map[string]string{
		{"permissions": `{"network":["*","api.example.com"]}`},
		{"permissions": `{"network":["{setting:server}"]}`}, // no such setting
		{"permissions": `{"network":["{setting:pw}"]}`, "settings": `[{"key":"pw","label":"密码","type":"password"}]`},
		{"permissions": `{"network":["{setting:x}"]}`, "settings": `[{"key":"x","label":"x","type":"color"}]`}, // a text now
		{"permissions": `{"network":["{storage:server}"]}`},
		{"permissions": `{"network":["{setting:server}:8080"]}`, "settings": serverSetting},
	} {
		if _, err := ParseManifest(rawManifest(bad), ""); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestManifestRequestHeaders(t *testing.T) {
	base := map[string]string{
		"permissions": `{"network":["api.example.com","*.cdn.example.com","{setting:server}"]}`,
		"settings":    serverSetting,
	}
	with := func(rh string) map[string]string {
		m := map[string]string{"requestHeaders": rh}
		for k, v := range base {
			m[k] = v
		}
		return m
	}
	m, err := ParseManifest(rawManifest(with(`[
		{"hosts":["img.cdn.example.com","*.cdn.example.com"],"kinds":["image"],"headers":{"Referer":"https://example.com/","X-App":"1"}},
		{"hosts":["{setting:server}"],"headers":{"Authorization":"Bearer {storage:token}","Cookie":"s={setting:server}"}},
		{"hosts":["api.example.com"],"kinds":["teleport"],"headers":{"X-A":"1"}},
		{"hosts":["api.example.com"],"headers":{"X-Broken":"a\nb"}}
	]`)), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.RequestHeaders) != 2 {
		t.Fatalf("rules = %+v (a rule of no known kind and one with a line break go)", m.RequestHeaders)
	}
	if got := AddedHosts(nil, m.Permissions()); !slices.Contains(got, CredentialPrefix+"{setting:server}") {
		t.Errorf("permissions = %v", got)
	}
	for _, bad := range []string{
		`{}`,
		`[{"hosts":["*"],"headers":{"Referer":"x"}}]`,
		`[{"hosts":["other.example.com"],"headers":{"Referer":"x"}}]`,
		`[{"hosts":["cdn.example.com"],"headers":{"Referer":"x"}}]`, // the wildcard's apex is not in it
		`[{"hosts":["{setting:other}"],"headers":{"Referer":"x"}}]`,
		`[{"hosts":["api.example.com"],"headers":{"Host":"x"}}]`,
		`[{"hosts":["api.example.com"],"headers":{"Range":"bytes=0-"}}]`,
		`[{"hosts":["api.example.com"],"headers":{"Accept":"x"}}]`,
		`[{"hosts":["api.example.com"],"headers":{"X Bad":"x"}}]`,
		`[{"hosts":["api.example.com"],"headers":{"X-":"x"}}]`,
		`[{"hosts":["api.example.com"],"headers":{"X-A":"{setting:nope}"}}]`,
		`[{"hosts":["api.example.com"],"headers":{"X-A":"{storage:}"}}]`,
		`[{"hosts":["api.example.com"],"headers":{}}]`,
		`[{"hosts":[],"headers":{"X-A":"1"}}]`,
		`[{"hosts":["api.example.com"],"headers":{"X-A":"` + strings.Repeat("a", 513) + `"}}]`,
		`[{"hosts":["api.example.com"],"headers":{"X-A":"a\u0000b"}}]`,
		`[` + strings.Repeat(`{"hosts":["api.example.com"],"headers":{"X-A":"1"}},`, 16) + `{"hosts":["api.example.com"],"headers":{"X-A":"1"}}]`,
	} {
		if _, err := ParseManifest(rawManifest(with(bad)), ""); err == nil {
			t.Errorf("requestHeaders %s accepted", bad)
		}
	}
	// * covers every host but the user's server.
	if _, err := ParseManifest(rawManifest(map[string]string{
		"permissions":    `{"network":["*"]}`,
		"requestHeaders": `[{"hosts":["img.example.com","*.cdn.example.com"],"headers":{"Referer":"x"}}]`,
	}), ""); err != nil {
		t.Errorf("hosts under *: %v", err)
	}
	// images is a field the host does not know: not read.
	m, err = ParseManifest(rawManifest(map[string]string{
		"permissions":    `{"network":["api.example.com"]}`,
		"images":         `{"headers":{"Cookie":"refused alone"}}`,
		"requestHeaders": `[{"hosts":["api.example.com"],"headers":{"X-A":"1"}}]`,
	}), "")
	if err != nil || len(m.RequestHeaders) != 1 || m.RequestHeaders[0].Headers[0].Name != "X-A" {
		t.Fatalf("images beside requestHeaders = %+v, %v", m.RequestHeaders, err)
	}
}

func TestRequestHeadersFillAndMerge(t *testing.T) {
	m, err := ParseManifest(rawManifest(map[string]string{
		"permissions": `{"network":["api.example.com","*.cdn.example.com","{setting:server}"]}`,
		"settings":    serverSetting,
		"requestHeaders": `[
			{"hosts":["*.cdn.example.com","{setting:server}"],"headers":{"Referer":"first","X-Both":"first"}},
			{"hosts":["{setting:server}"],"kinds":["media"],"headers":{"X-Both":"second","Authorization":"Bearer {storage:token}"}},
			{"hosts":["{setting:server}"],"kinds":["image"],"headers":{"X-Img":"{setting:server}/x"}}
		]`,
	}), "")
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]string{"server": "http://10.0.0.2:8096"}
	storage := map[string]string{}
	get := func(raw, kind string) map[string]string {
		u, _ := url.Parse(raw)
		return requestHeaders(m.RequestHeaders, u, kind, func(k string) string { return settings[k] }, func(k string) string { return storage[k] })
	}
	if h := get("http://10.0.0.2:8096/v.mp4", KindMedia); h["X-Both"] != "second" || h["Referer"] != "first" || h["Authorization"] != "" {
		t.Errorf("media before sign-in = %v", h)
	}
	storage["token"] = "t0k"
	if h := get("http://10.0.0.2:8096/v.mp4", KindMedia); h["Authorization"] != "Bearer t0k" {
		t.Errorf("media = %v", h)
	}
	if h := get("http://10.0.0.2:8096/i.jpg", KindImage); h["X-Both"] != "first" || h["X-Img"] != "http://10.0.0.2:8096/x" || h["Authorization"] != "" {
		t.Errorf("image = %v", h)
	}
	if h := get("https://10.0.0.2:8096/v.mp4", KindMedia); h != nil {
		t.Errorf("another scheme of the server = %v", h)
	}
	if h := get("https://a.cdn.example.com/i.jpg", KindImage); h["Referer"] != "first" || len(h) != 2 {
		t.Errorf("cdn = %v", h)
	}
	if h := get("https://api.example.com/i.jpg", KindImage); h != nil {
		t.Errorf("a host of no rule = %v", h)
	}
	storage["token"] = "t0k\r\nX-Evil: 1"
	if h := get("http://10.0.0.2:8096/v.mp4", KindMedia); h["Authorization"] != "" {
		t.Errorf("a value with a line break was sent: %v", h)
	}
	settings["server"] = ""
	if h := get("http://10.0.0.2:8096/v.mp4", KindMedia); h != nil {
		t.Errorf("a server no longer set = %v", h)
	}
}

func TestCapabilitiesFromExports(t *testing.T) {
	js := stubJS + `export function search() { return {}; }
export function suggest() { return {}; }
export function refresh() { return {}; }
export function account() { return null; }
export function signIn() { return {}; }
`
	dir := writeDir(t, map[string]string{"plugin.json": string(rawManifest(nil)), "index.js": js})
	p, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	info := p.Info()
	for _, c := range []source.Capability{source.CapSearch, source.CapSearchSuggest, source.CapRefresh} {
		if !info.Has(c) {
			t.Errorf("no %s", c)
		}
	}
	for _, c := range []source.Capability{source.CapDanmaku, source.CapSearchHome, source.CapAccount} {
		if info.Has(c) {
			t.Errorf("%s without its exports", c)
		}
	}
	dir = writeDir(t, map[string]string{"plugin.json": string(rawManifest(nil)),
		"index.js": js + "export function signOut() {}\n"})
	if p, err := Open(dir, Options{}); err != nil || !p.Info().Has(source.CapAccount) {
		t.Errorf("account with its three exports: %v", err)
	}
	// A capabilities field is a field the host does not know: it gives
	// nothing, and asks for nothing.
	dir = writeDir(t, map[string]string{"plugin.json": string(rawManifest(map[string]string{"capabilities": `["danmaku"]`})), "index.js": js})
	if p, err := Open(dir, Options{}); err != nil || p.Info().Has(source.CapDanmaku) {
		t.Errorf("a declared capability not exported: %v", err)
	}
}

func TestAddedHosts(t *testing.T) {
	for _, c := range []struct {
		before, now, want []string
	}{
		{[]string{"a.com"}, []string{"a.com"}, nil},
		{[]string{"a.com"}, []string{"a.com", "b.com"}, []string{"b.com"}},
		{[]string{"a.com"}, []string{"*"}, []string{"*"}},
		{[]string{"*"}, []string{"a.com", "*.b.com"}, nil},
		{[]string{"*"}, []string{"{setting:server}"}, []string{"{setting:server}"}},
		{[]string{"*.b.com"}, []string{"x.b.com", "*.y.b.com"}, nil},
		{[]string{"x.b.com"}, []string{"*.b.com"}, []string{"*.b.com"}},
		{[]string{"{setting:server}"}, []string{"{setting:server}", "{setting:other}"}, []string{"{setting:other}"}},
		{[]string{"a.com"}, []string{"a.com", CredentialPrefix + "a.com"}, []string{CredentialPrefix + "a.com"}},
		{[]string{"*", CredentialPrefix + "*.a.com"}, []string{"*", CredentialPrefix + "x.a.com"}, nil},
		{[]string{"*", CredentialPrefix + "a.com"}, []string{"*", CredentialPrefix + "b.com"}, []string{CredentialPrefix + "b.com"}},
	} {
		if got := AddedHosts(c.before, c.now); !slices.Equal(got, c.want) {
			t.Errorf("AddedHosts(%v, %v) = %v, want %v", c.before, c.now, got, c.want)
		}
	}
}

// serverEnv runs the userserver plugin against a server on loopback that
// the user filled in, and another that stands for the rest of this
// machine. Neither is exempt from the guard.
type serverEnv struct {
	p           *Plugin
	nas, inside *httptest.Server
	dir         string
}

func newServerEnv(t *testing.T) *serverEnv {
	t.Helper()
	e := &serverEnv{dir: t.TempDir()}
	e.nas = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/to":
			http.Redirect(w, r, r.URL.Query().Get("u"), http.StatusFound)
		default:
			fmt.Fprintf(w, "nas %s auth=%q key=%q", r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("X-Key"))
		}
	}))
	t.Cleanup(e.nas.Close)
	e.inside = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "inside secrets")
	}))
	t.Cleanup(e.inside.Close)
	guard := &netguard.Guard{Lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "api.example.test", "nas.lan":
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		case "metadata.lan":
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}}
	e.p = open(t, "userserver", Options{Guard: guard, DataDir: e.dir, Timeout: 5 * time.Second})
	return e
}

func (e *serverEnv) fetch(u string) (string, error) {
	page, err := e.p.Collection(context.Background(), source.CollectionRequest{ID: u})
	if err != nil {
		return "", err
	}
	return page.Title, nil
}

func (e *serverEnv) set(t *testing.T, key, value string) {
	t.Helper()
	if _, err := e.p.SetSetting(key, value); err != nil {
		t.Fatalf("SetSetting(%s, %q): %v", key, value, err)
	}
}

// A source whose required setting is not filled in is not called.
func TestSetupNeededCallsNothing(t *testing.T) {
	e := newServerEnv(t)
	if !e.p.NeedsSetup() || len(e.p.MissingSettings()) != 1 {
		t.Fatal("the missing server is not told")
	}
	ctx := context.Background()
	_, err := e.p.Navigation(ctx)
	if code(err) != source.ErrSetup || source.Message(err) != SetupMessage {
		t.Fatalf("navigation = %v", err)
	}
	if _, err := e.p.Collection(ctx, source.CollectionRequest{ID: "settings"}); code(err) != source.ErrSetup {
		t.Fatalf("collection = %v", err)
	}
	if _, err := e.p.Search(ctx, source.SearchRequest{Query: "x"}); code(err) != source.ErrSetup {
		t.Fatalf("search = %v", err)
	}
	if strings.Contains(e.p.Logs().Text(), "用时") {
		t.Errorf("the plugin ran:\n%s", e.p.Logs().Text())
	}
	e.set(t, "server", e.nas.URL)
	if e.p.NeedsSetup() {
		t.Fatal("still needs setup")
	}
	if _, err := e.p.Navigation(ctx); err != nil {
		t.Fatal(err)
	}
}

// host.setting reads the values as kept; they stay in the plugin's data.
func TestHostSetting(t *testing.T) {
	e := newServerEnv(t)
	e.set(t, "server", e.nas.URL+"/")
	e.set(t, "key", "s3cret")
	e.set(t, "hd", "true")
	if _, err := e.p.SetSetting("quality", "1080"); err == nil {
		t.Error("an option not offered was kept")
	}
	if _, err := e.p.SetSetting("nope", "x"); err == nil {
		t.Error("a setting the manifest has not was kept")
	}
	if _, err := e.p.SetSetting("server", "ftp://nas"); err == nil {
		t.Error("a bad url was kept")
	}
	body, err := e.fetch("settings")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	json.Unmarshal([]byte(body), &got)
	if got["server"] != e.nas.URL || got["key"] != "s3cret" || got["hd"] != "true" || got["quality"] != nil || got["nope"] != nil {
		t.Errorf("settings = %v", got)
	}
	data, err := os.ReadFile(filepath.Join(e.dir, "userserver", "settings.json"))
	if err != nil || !strings.Contains(string(data), "s3cret") {
		t.Fatalf("settings.json = %s, %v", data, err)
	}
	// Another plugin of the same data reads them.
	p2 := open(t, "userserver", Options{DataDir: e.dir})
	if p2.Setting("key") != "s3cret" || p2.Setting("server") != e.nas.URL {
		t.Errorf("reopened = %v", p2.SettingValues())
	}
	// "" takes a value away.
	e.set(t, "key", "")
	if e.p.Setting("key") != "" {
		t.Error("the value stayed")
	}
	// A plugin closed for its uninstall does not write them again.
	e.p.Close()
	os.RemoveAll(filepath.Join(e.dir, "userserver"))
	e.p.SetSetting("hd", "false")
	if _, err := os.Stat(filepath.Join(e.dir, "userserver")); !os.IsNotExist(err) {
		t.Error("a closed plugin wrote its settings")
	}
}

func TestSetupErrorFromPlugin(t *testing.T) {
	e := newServerEnv(t)
	e.set(t, "server", e.nas.URL)
	_, err := e.fetch("setup")
	if code(err) != source.ErrSetup || source.Message(err) != "服务器地址不对" {
		t.Fatalf("setup = %v", err)
	}
}

// The server of the setting is reached, on loopback; nothing else inside
// is, by address, by name, or by redirect.
func TestUserServerReach(t *testing.T) {
	e := newServerEnv(t)
	e.set(t, "server", e.nas.URL)
	e.set(t, "key", "k")
	if _, err := e.fetch("token"); err == nil {
		t.Fatal("token stored without filters")
	}
	e.p.storage.Set("token", "t0k")
	body, err := e.fetch(e.nas.URL + "/items")
	// The plugin's own fetches get no request headers: they are for the
	// host's requests of images and media.
	if err != nil || body != `nas /items auth="" key=""` {
		t.Fatalf("server = %q, %v", body, err)
	}
	_, nasPort, _ := net.SplitHostPort(e.nas.Listener.Addr().String())
	_, insidePort, _ := net.SplitHostPort(e.inside.Listener.Addr().String())
	for _, u := range []string{
		e.inside.URL + "/",                        // another port of loopback
		"http://localhost:" + nasPort + "/",       // the server under another name
		"http://nas.lan:" + nasPort + "/",         // a name resolving to it
		"https://127.0.0.1:" + nasPort + "/",      // another scheme
		"http://api.example.test:" + insidePort,   // a declared name resolving inside
		"http://169.254.169.254/latest/meta-data", // metadata
		e.nas.URL + "/to?u=" + url.QueryEscape(e.inside.URL+"/"),
		e.nas.URL + "/to?u=" + url.QueryEscape("http://api.example.test:"+insidePort+"/"),
	} {
		if body, err := e.fetch(u); err == nil {
			t.Errorf("%s reached: %q", u, body)
		}
	}
	// A redirect back to the server is followed.
	if body, err := e.fetch(e.nas.URL + "/to?u=" + url.QueryEscape(e.nas.URL+"/back")); err != nil || !strings.HasPrefix(body, "nas /back") {
		t.Errorf("redirect on the server = %q, %v", body, err)
	}
	// Once the setting changes the old server is out of reach.
	e.set(t, "server", "http://nas.lan:"+nasPort)
	if body, err := e.fetch(e.nas.URL + "/items"); err == nil {
		t.Errorf("the old server reached: %q", body)
	}
	if body, err := e.fetch("http://nas.lan:" + nasPort + "/items"); err != nil || !strings.HasPrefix(body, "nas /items") {
		t.Errorf("the server by name = %q, %v", body, err)
	}
}

// A server whose name resolves to a metadata address, or that is one, is
// refused.
func TestUserServerMetadataRefused(t *testing.T) {
	e := newServerEnv(t)
	for _, s := range []string{"http://metadata.lan", "http://169.254.169.254", "http://[fe80::1]:8080"} {
		e.set(t, "server", s)
		if body, err := e.fetch(s + "/latest/meta-data"); err == nil {
			t.Errorf("%s reached: %q", s, body)
		}
	}
}

// Images and media of the server go with the request headers, and their
// URLs are kept by the cleaning of what the plugin returns.
func TestUserServerImagesAndHeaders(t *testing.T) {
	e := newServerEnv(t)
	e.set(t, "server", e.nas.URL)
	e.set(t, "key", "k")
	e.p.storage.Set("token", "t0k")
	page, err := e.p.Collection(context.Background(), source.CollectionRequest{ID: "cover"})
	if err != nil || len(page.Items) != 1 || !strings.HasPrefix(page.Items[0].Image, e.nas.URL+"/img/") {
		t.Fatalf("cover = %+v, %v", page, err)
	}
	img := source.SizedImage(page.Items[0].Image, 480)
	resp, err := e.p.ImageClient().Get(img)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 256)
	n, _ := resp.Body.Read(buf)
	if got := string(buf[:n]); got != `nas /img/480.jpg auth="Bearer t0k" key="k"` {
		t.Errorf("image = %q", got)
	}
	u, _ := url.Parse(e.nas.URL + "/v.mp4")
	if h := e.p.RequestHeaders(u, KindMedia); h["X-Key"] != "media-k" || h["Authorization"] != "Bearer t0k" {
		t.Errorf("media headers = %v", h)
	}
	pb, err := e.p.Play(context.Background(), source.PlayRequest{MediaID: "1", EpisodeID: "1"})
	if err != nil || len(pb.Streams) != 1 || pb.Streams[0].URL != e.nas.URL+"/v.mp4" {
		t.Fatalf("play = %+v, %v", pb, err)
	}
}

// Two plugins of one id, the developer mode's and the installed one,
// share their settings file: neither loses what the other kept.
func TestSettingsSharedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s", "settings.json")
	a, b := OpenSettings(path), OpenSettings(path)
	if err := a.Set("server", "http://nas.lan"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("key", "k"); err != nil {
		t.Fatal(err)
	}
	if err := a.Set("hd", "true"); err != nil {
		t.Fatal(err)
	}
	got := OpenSettings(path).Values()
	if got["server"] != "http://nas.lan" || got["key"] != "k" || got["hd"] != "true" {
		t.Fatalf("saved %v", got)
	}
}

// host.storage is shared the same way: neither plugin of an id loses
// what the other kept, nor brings back what the other deleted.
func TestStorageSharedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s", "storage.json")
	a, b := OpenStorage(path), OpenStorage(path)
	if err := a.Set("token", "t"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("user", "u"); err != nil {
		t.Fatal(err)
	}
	if err := a.Set("other", "o"); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete("token"); err != nil {
		t.Fatal(err)
	}
	if err := a.Set("x", "1"); err != nil {
		t.Fatal(err)
	}
	c := OpenStorage(path)
	for k, want := range map[string]string{"user": "u", "other": "o", "x": "1"} {
		if v, _ := c.Get(k); v != want {
			t.Errorf("%s = %q, want %q", k, v, want)
		}
	}
	if _, ok := c.Get("token"); ok {
		t.Error("a deleted value came back")
	}
}
