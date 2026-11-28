package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

const installJS = `export function navigation() { return { items: [{ id: "home", title: "首页" }] }; }
export function collection() { return { items: [] }; }
export function media() { return {}; }
export function play() { return {}; }
`

// fakeSite serves the index as the website does and releases as GitHub
// does.
type fakeSite struct {
	*httptest.Server
	mu       sync.Mutex
	index    plugin.Index
	releases map[string][]byte // "repo@version" → plugin.zip
	latest   map[string]string
}

func newFakeSite(t *testing.T) *fakeSite {
	s := &fakeSite{releases: map[string][]byte{}, latest: map[string]string{}}
	s.index.Version = 1
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.URL.Path == "/plugins.json" {
			json.NewEncoder(w).Encode(s.index)
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) == 4 && parts[3] == "latest" {
			http.Redirect(w, r, "/"+parts[0]+"/"+parts[1]+"/releases/tag/v"+s.latest[parts[0]+"/"+parts[1]], http.StatusFound)
			return
		}
		if len(parts) == 6 && parts[5] == "plugin.zip" {
			if z, ok := s.releases[parts[0]+"/"+parts[1]+"@"+strings.TrimPrefix(parts[4], "v")]; ok {
				w.Write(z)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

// publish releases a plugin and lists it in the index.
func (s *fakeSite) publish(t *testing.T, repo, id, version string, hosts ...string) {
	net, _ := json.Marshal(hosts)
	man := fmt.Sprintf(`{"id":%q,"name":"测试片源","kind":"source","version":%q,"apiVersion":1,"main":"index.js","permissions":{"network":%s}}`, id, version, net)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"plugin.json": man, "index.js": installJS} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	sum := sha256.Sum256(buf.Bytes())
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releases[repo+"@"+version] = buf.Bytes()
	s.latest[repo] = version
	e := plugin.IndexEntry{ID: id, Name: "测试片源", Kind: "source", Repo: repo, Version: version, APIVersion: 1,
		Network: hosts, URL: plugin.ReleaseURL(repo, version), SHA256: hex.EncodeToString(sum[:]), Size: int64(buf.Len())}
	for i := range s.index.Plugins {
		if s.index.Plugins[i].Repo == repo {
			s.index.Plugins[i] = e
			return
		}
	}
	s.index.Plugins = append(s.index.Plugins, e)
}

// installApp is an app keeping its data in dir, which installs from site.
func installApp(t *testing.T, site *fakeSite, dir string) (*App, func(func() bool)) {
	t.Helper()
	done := make(chan func(), 64)
	app := &App{Lib: testLibrary(t), warmed: true, Search: &searchState{}, DataDir: dir, post: func(fn func()) { done <- fn }}
	app.initInstalled(&plugin.Fetcher{Client: site.Client(), GitHub: site.URL, Index: site.URL + "/plugins.json"})
	// until runs what comes back until cond holds.
	until := func(cond func() bool) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for !cond() {
			select {
			case fn := <-done:
				fn()
			case <-deadline:
				t.Fatal("timed out")
			}
		}
		for {
			select {
			case fn := <-done:
				fn()
			case <-time.After(50 * time.Millisecond):
				return
			}
		}
	}
	return app, until
}

func TestInstallUpdateUninstall(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/test", "test", "1.0.0", "a.example.com")
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	st := &app.Plugins

	// A link opens the install for the user to agree to; it installs
	// nothing itself.
	app.OpenLink("ichiwa://install-plugin?repo=owner%2Ftest")
	if app.Page != PageSources {
		t.Fatalf("page = %q", app.Page)
	}
	until(func() bool { return st.Offer != nil || st.PrepareErr != "" })
	if st.PrepareErr != "" || !st.OfferOpen || !st.Offer.Listed || st.Offer.Stale {
		t.Fatalf("offer %+v, %q", st.Offer, st.PrepareErr)
	}
	if len(app.InstalledList()) != 0 {
		t.Fatal("installed before the user agreed")
	}
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	p, ok := app.Src.(*plugin.Plugin)
	if !ok || p.Info().ID != "test" || !app.IsInstalled(p) {
		t.Fatalf("shown %v, toast %q", app.Src, app.Toast)
	}
	if rec, _ := app.Installed("test"); rec.Repo != "owner/test" || rec.Version != "1.0.0" {
		t.Fatalf("record = %+v", rec)
	}

	// An update to the same hosts installs by itself, in place.
	site.publish(t, "owner/test", "test", "1.1.0", "a.example.com")
	app.CheckUpdates(false)
	until(func() bool { return !st.Checking })
	if app.Src != source.Source(p) || p.Info().Version != "1.1.0" {
		t.Fatalf("after the update: %v %s", app.Src, p.Info().Version)
	}

	// One that reaches a new host waits for the user.
	site.publish(t, "owner/test", "test", "1.2.0", "a.example.com", "b.example.com")
	app.CheckUpdates(true)
	until(func() bool { return !st.Checking })
	if p.Info().Version != "1.1.0" || st.Updates["test"] == nil || fmt.Sprint(st.Updates["test"].Added) != "[b.example.com]" {
		t.Fatalf("updated without asking: %s, %+v", p.Info().Version, st.Updates)
	}
	app.ConfirmUpdate("test")
	if !st.OfferOpen || st.Offer.Installed != "1.1.0" {
		t.Fatalf("offer = %+v", st.Offer)
	}
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	if p.Info().Version != "1.2.0" || st.Updates["test"] != nil {
		t.Fatalf("confirmed update: %s", p.Info().Version)
	}

	// What is installed loads at the next launch.
	again, _ := installApp(t, site, dir)
	if s := again.Sources.Get("test"); s == nil || s.Info().Version != "1.2.0" {
		t.Fatalf("next launch: %v", s)
	}

	// Blocked: no more updates, and the user is told.
	site.mu.Lock()
	site.index.Blocked.Repos = []string{"owner/test"}
	site.mu.Unlock()
	site.publish(t, "owner/test", "test", "1.3.0", "a.example.com", "b.example.com")
	app.CheckUpdates(false)
	until(func() bool { return !st.Checking })
	if !st.Blocked["test"] || p.Info().Version != "1.2.0" {
		t.Fatalf("blocked: %v %s", st.Blocked, p.Info().Version)
	}
	// Nor can it be installed again.
	app.Uninstall("test")
	app.PrepareInstall("owner/test")
	until(func() bool { return st.Preparing == "" })
	if st.PrepareErr != plugin.ErrBlocked.Error() {
		t.Fatalf("install of a blocked plugin: %q", st.PrepareErr)
	}

	// Uninstalled: gone from the sources and the disk.
	if app.Src != nil || app.Sources.Get("test") != nil || len(app.InstalledList()) != 0 {
		t.Fatalf("after uninstalling: %v", app.Src)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "installed", "test.zip")); err == nil {
		t.Error("the package stays")
	}
}

func TestInstallFromRepoOutsideTheIndex(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/listed", "listed", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	// Released, but not in the index.
	site.mu.Lock()
	site.index.Plugins = nil
	site.mu.Unlock()
	app.Plugins.Repo = "https://github.com/owner/listed"
	app.PrepareInstall(app.Plugins.Repo)
	until(func() bool { return st.Preparing == "" })
	if st.Offer == nil || st.Offer.Listed {
		t.Fatalf("offer %+v, %q", st.Offer, st.PrepareErr)
	}
	app.CancelOffer()
	if st.Offer != nil || len(app.InstalledList()) != 0 {
		t.Fatal("still offered")
	}

	// The index cannot be read now: the one read before is used, and
	// the user told so.
	site.Close()
	app.PrepareInstall("owner/listed")
	until(func() bool { return st.Preparing == "" })
	if !st.IndexStale || st.Index == nil {
		t.Fatalf("index stale %v", st.IndexStale)
	}
}

func TestInstallNeedsAnIndex(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	site.Close()
	app.PrepareInstall("owner/p")
	until(func() bool { return app.Plugins.Preparing == "" })
	if app.Plugins.PrepareErr != plugin.ErrNoIndex.Error() || app.Plugins.Offer != nil {
		t.Fatalf("without an index: %q", app.Plugins.PrepareErr)
	}
}

func TestLinkRepo(t *testing.T) {
	for q, want := range map[string]string{
		"repo=giuem/ichiwa-hongguo":              "giuem/ichiwa-hongguo",
		"repo=giuem%2Fichiwa-hongguo&x=1":        "giuem/ichiwa-hongguo",
		"utm=a&repo=a/b":                         "a/b",
		"repo=a/b&repo=a/b":                      "",
		"":                                       "",
		"repo=a%252Fb":                           "", // decoded once only
		"repo=a/..":                              "",
		"repo=a/b%0A":                            "",
		"repo=https://github.com/a/b":            "",
		"repo=-a/b":                              "",
		"repo=a/b/c":                             "",
		"repo=" + strings.Repeat("a", 40) + "/b": "",
	} {
		got, ok := linkRepo(q)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v", q, got, ok)
		}
	}
	app := &App{Lib: testLibrary(t), Search: &searchState{}}
	for link, toast := range map[string]string{
		"ichiwa://install-plugin?repo=a/b&repo=c/d": "链接不对",
		"ichiwa://open-thing?repo=a/b":              "需要更新一集才能打开这个链接",
	} {
		app.Toast = ""
		app.OpenLink(link)
		if app.Toast != toast {
			t.Errorf("%s: %q", link, app.Toast)
		}
	}
}
