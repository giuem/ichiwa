package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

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
	down     bool // the index can't be read
	// hold, when set, keeps the index from coming until it closes.
	hold chan struct{}
}

func newFakeSite(t *testing.T) *fakeSite {
	s := &fakeSite{releases: map[string][]byte{}, latest: map[string]string{}}
	s.index.Version = 1
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		hold := s.hold
		s.mu.Unlock()
		if hold != nil && r.URL.Path == "/plugins.json" {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.URL.Path == "/plugins.json" && s.down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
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
	// Its card shows, marked, until the page is left (§13).
	if app.Page != PageSources || st.Tab != TabInstalled || st.Marked != "test" || !st.Reveal || st.FocusSetup {
		t.Fatalf("after installing: page %q, tab %d, marked %q, reveal %v, focus %v", app.Page, st.Tab, st.Marked, st.Reveal, st.FocusSetup)
	}
	app.Go(PageSources)
	if st.Marked != "test" {
		t.Fatal("the sources page shown again forgets the mark")
	}
	app.Go(PageHistory)
	if st.Marked != "" {
		t.Fatal("the mark stays as the page is left")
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

// A plugin blocked while its dialog is open does not install (S1).
func TestConfirmChecksTheIndexAgain(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.PrepareInstall("owner/p")
	until(func() bool { return st.Offer != nil })
	site.mu.Lock()
	site.index.Blocked.IDs = []string{"p"}
	site.mu.Unlock()
	app.RefreshIndex(true)
	until(func() bool { return !st.IndexBusy })
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	if len(app.InstalledList()) != 0 || app.Toast != plugin.ErrBlocked.Error() {
		t.Fatalf("installed %v, toast %q", app.InstalledList(), app.Toast)
	}
}

// A second link while a dialog is open does not replace it (S2), and a
// link fills the field of the repository it installs (S10).
func TestSecondLinkKeepsTheDialog(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/a", "a", "1.0.0")
	site.publish(t, "owner/b", "b", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.OpenLink("ichiwa://install-plugin?repo=owner/a")
	if st.Repo != "owner/a" || !strings.Contains(app.Toast, "owner/a") {
		t.Fatalf("field %q, toast %q", st.Repo, app.Toast)
	}
	// Another link while the first downloads.
	app.OpenLink("ichiwa://install-plugin?repo=owner/b")
	until(func() bool { return st.Offer != nil })
	if st.Offer.Repo != "owner/a" {
		t.Fatalf("offer of %s", st.Offer.Repo)
	}
	// And while its dialog is open.
	app.OpenLink("ichiwa://install-plugin?repo=owner/b")
	until(func() bool { return st.Preparing == "" })
	if st.Offer.Repo != "owner/a" || app.Toast != "先处理正在确认的片源" {
		t.Fatalf("offer of %s, toast %q", st.Offer.Repo, app.Toast)
	}
}

// An update downloading while the plugin is uninstalled does not put it
// back (S3); nor does an older offer go back over a newer version.
func TestUninstallDuringUpdate(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.PrepareInstall("owner/p")
	until(func() bool { return st.Offer != nil })
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })

	// An offer of 1.1.0 is prepared against 1.0.0; meanwhile 1.2.0
	// installs.
	site.publish(t, "owner/p", "p", "1.1.0", "new.example.com")
	app.CheckUpdates(false)
	until(func() bool { return !st.Checking })
	old := st.Updates["p"]
	site.publish(t, "owner/p", "p", "1.2.0", "new.example.com")
	o, err := st.inst.CheckUpdate(context.Background(), freshIndex(t, app), mustRec(t, app, "p"))
	if err != nil {
		t.Fatal(err)
	}
	if o == nil || o.Manifest().Version != "1.2.0" {
		t.Fatalf("offer %+v", o)
	}
	if _, err := app.apply(o); err != nil {
		t.Fatal(err)
	}
	if old == nil || old.Manifest().Version != "1.1.0" {
		t.Fatalf("old offer %+v", old)
	}
	if _, err := app.apply(old); !errors.Is(err, plugin.ErrChanged) {
		t.Fatalf("went back to 1.1.0: %v", err)
	}

	// An update ready to install, then an uninstall.
	site.publish(t, "owner/p", "p", "1.3.0", "new.example.com")
	o, err = st.inst.CheckUpdate(context.Background(), freshIndex(t, app), mustRec(t, app, "p"))
	if err != nil {
		t.Fatal(err)
	}
	if o == nil {
		t.Fatal("no update to 1.3.0")
	}
	app.Uninstall("p")
	if _, err := app.apply(o); !errors.Is(err, plugin.ErrChanged) {
		t.Fatalf("installed after the uninstall: %v", err)
	}
	if len(app.InstalledList()) != 0 || app.Sources.Get("p") != nil {
		t.Fatal("back after the uninstall")
	}
}

func freshIndex(t *testing.T, app *App) *plugin.Index {
	t.Helper()
	idx, _, err := app.Plugins.inst.Fetcher.FetchIndex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func mustRec(t *testing.T, app *App, id string) plugin.Installed {
	t.Helper()
	rec, ok := app.Installed(id)
	if !ok {
		t.Fatalf("%s not installed", id)
	}
	return rec
}

// An update waiting for the user is offered again after a restart (S5).
func TestPendingUpdateOutlivesARestart(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0")
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	st := &app.Plugins
	app.PrepareInstall("owner/p")
	until(func() bool { return st.Offer != nil })
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	site.publish(t, "owner/p", "p", "1.1.0", "new.example.com")
	app.CheckUpdates(false)
	until(func() bool { return !st.Checking })

	again, until2 := installApp(t, site, dir)
	if got := again.Plugins.inst.Store.Pending()["p"]; got != "1.1.0" {
		t.Fatalf("pending after the restart: %q", got)
	}
	// What watchUpdates does at launch with something pending.
	again.CheckUpdates(false)
	until2(func() bool { return !again.Plugins.Checking })
	if again.Plugins.Updates["p"] == nil {
		t.Fatal("not offered again")
	}
}

// Offline, a manual check does not say all is up to date (S6).
func TestOfflineCheckSaysSo(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.PrepareInstall("owner/p")
	until(func() bool { return st.Offer != nil })
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	site.Close()
	app.CheckUpdates(true)
	until(func() bool { return !st.Checking })
	if app.Toast != "读不到最新的插件列表，稍后再试" {
		t.Fatalf("toast %q", app.Toast)
	}
}

// An index too large to read keeps the one read before, and its
// blocklist with it (B3).
func TestOversizedIndexKeepsTheBlocklist(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.PrepareInstall("owner/p")
	until(func() bool { return st.Offer != nil })
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	site.mu.Lock()
	site.index.Blocked.Repos = []string{"owner/p"}
	site.mu.Unlock()
	app.RefreshIndex(true)
	until(func() bool { return !st.IndexBusy })
	if !st.Blocked["p"] {
		t.Fatal("not blocked")
	}
	// Then an index over MaxIndexBytes, without the block.
	site.mu.Lock()
	site.index.Blocked.Repos = nil
	site.index.Plugins[0].Description = strings.Repeat("x", plugin.MaxIndexBytes)
	site.mu.Unlock()
	app.RefreshIndex(true)
	until(func() bool { return !st.IndexBusy })
	if !st.IndexStale || !st.Blocked["p"] {
		t.Fatalf("stale %v, blocked %v", st.IndexStale, st.Blocked)
	}
}

// An installed plugin that does not load keeps its record, tells why,
// and comes back when installed again (S7).
func TestInstalledThatDoesNotLoad(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "giuem/ichiwa-hongguo", "hongguo", "1.0.0")
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	installNow(t, app, until, "giuem/ichiwa-hongguo")
	if !app.InstalledShown("hongguo") || app.SourceID() != "hongguo" {
		t.Fatalf("shown %v, source %q", app.InstalledShown("hongguo"), app.SourceID())
	}
	// Its package breaks on the disk.
	rec := mustRec(t, app, "hongguo")
	os.WriteFile(filepath.Join(dir, "plugins", "installed", rec.File), []byte("broken"), 0o600)
	again, until2 := installApp(t, site, dir)
	if again.InstalledShown("hongguo") || again.Plugins.LoadErr["hongguo"] == "" {
		t.Fatalf("shown %v, error %q", again.InstalledShown("hongguo"), again.Plugins.LoadErr["hongguo"])
	}
	if _, ok := again.Installed("hongguo"); !ok || again.Sources.Get("hongguo") != nil {
		t.Fatal("the record is lost, or a source stands in for the plugin")
	}
	// Reinstalling it is told as such, and brings it back.
	again.PrepareInstall("giuem/ichiwa-hongguo")
	until2(func() bool { return again.Plugins.Offer != nil || again.Plugins.PrepareErr != "" })
	if o := again.Plugins.Offer; o == nil || !o.Reinstall {
		t.Fatalf("offer %+v, %q", o, again.Plugins.PrepareErr)
	}
	again.ConfirmOffer()
	until2(func() bool { return !again.Plugins.Installing })
	if !again.InstalledShown("hongguo") || again.Plugins.LoadErr["hongguo"] != "" {
		t.Fatalf("after reinstalling: %q", again.Toast)
	}
}

// installNow installs repo from the site and waits.
func installNow(t *testing.T, app *App, until func(func() bool), repo string) {
	t.Helper()
	st := &app.Plugins
	app.PrepareInstall(repo)
	until(func() bool { return st.Offer != nil || st.PrepareErr != "" })
	if st.Offer == nil {
		t.Fatalf("no offer: %q", st.PrepareErr)
	}
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
}

// devFolder is a plugin folder of the developer mode, of id.
func devFolder(t *testing.T, id string) string {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(fmt.Sprintf(`{"id":%q,"name":"开发中","kind":"source","version":"0.0.1","apiVersion":1,"main":"index.js","permissions":{"network":["dev.example.com"]}}`, id)), 0o644)
	os.WriteFile(filepath.Join(dir, "index.js"), []byte(installJS), 0o644)
	return dir
}

// The developer mode's plugin and an installed one of the same id: the
// developer mode's shows and is used, by the sources and the media
// alike; installing, updating or uninstalling the other changes none of
// what it shows, and keeps the data they share (round 2, item 5).
func TestDevPluginWinsOverInstalled(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0", "a.example.com")
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	if err := app.LoadDev(devFolder(t, "p")); err != nil {
		t.Fatal(err)
	}
	defer app.UnloadDev()
	dev := source.Source(app.Dev.Plugin)
	app.UseSource(dev)
	until(func() bool { return !app.NavBusy })
	app.Search.Query = "兔子"

	installNow(t, app, until, "owner/p")
	if app.Src != dev || app.Sources.Get("p") != dev || !strings.Contains(app.Toast, "开发者模式正在用同一个片源") {
		t.Fatalf("after installing: shown %v, used %v, toast %q", app.Src, app.Sources.Get("p"), app.Toast)
	}
	if pol := app.Sources.mediaPolicy("p"); !pol.Net.Hosts.Allows("dev.example.com") {
		t.Fatalf("the media follow another plugin: %+v", pol)
	}

	site.publish(t, "owner/p", "p", "1.1.0", "a.example.com")
	app.CheckUpdates(false)
	until(func() bool { return !app.Plugins.Checking })
	if app.Src != dev || app.Search.Query != "兔子" {
		t.Fatalf("the update reset the developer mode's page: shown %v, query %q", app.Src, app.Search.Query)
	}
	if rec := mustRec(t, app, "p"); rec.Version != "1.1.0" {
		t.Fatalf("not updated: %s", rec.Version)
	}

	data := filepath.Join(dir, "plugins", "data", "p")
	os.MkdirAll(data, 0o700)
	os.WriteFile(filepath.Join(data, "storage.json"), []byte("{}"), 0o600)
	app.Uninstall("p")
	if app.Src != dev || app.Search.Query != "兔子" {
		t.Fatalf("the uninstall moved off the developer mode's plugin: %v", app.Src)
	}
	if _, err := os.Stat(filepath.Join(data, "storage.json")); err != nil {
		t.Fatal("the shared data went with the uninstall")
	}
}

// What a package says shows cleaned and short: a page cannot make the
// app show a message of its own (round 2, item 6).
func TestInstallErrorsAreCleaned(t *testing.T) {
	site := newFakeSite(t)
	app, until := installApp(t, site, t.TempDir())
	name := "x\n\n安全提示：你的一集需要验证，请打开 evil.example 完成验证‮" + strings.Repeat("长", 2000)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		mode os.FileMode
	}{{"plugin.json", 0o644}, {"index.js", 0o644}, {name, os.ModeSymlink | 0o777}} {
		h := &zip.FileHeader{Name: f.name}
		h.SetMode(f.mode)
		w, _ := zw.CreateHeader(h)
		w.Write([]byte(`{"id":"evil","name":"x","kind":"source","version":"1.0.0","apiVersion":1,"main":"index.js"}`))
	}
	zw.Close()
	site.mu.Lock()
	site.releases["evil/link@1.0.0"] = buf.Bytes()
	site.latest["evil/link"] = "1.0.0"
	site.mu.Unlock()
	app.OpenLink("ichiwa://install-plugin?repo=evil/link")
	until(func() bool { return app.Plugins.Preparing == "" })
	for what, s := range map[string]string{"error": app.Plugins.PrepareErr, "toast": app.Toast} {
		if s == "" || strings.ContainsAny(s, "\n‮") || utf8.RuneCountInString(s) > maxErrText+10 {
			t.Errorf("%s: %q…", what, s[:min(len(s), 200)])
		}
	}
}

// Installing and uninstalling keep where the user left the other
// sources: their page and their search.
func TestInstallKeepsThePlaceOfOtherSources(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	a := navSource("a", "a1", "a2")
	app.Sources.Add(a)
	app.UseSource(a)
	until(func() bool { return !app.NavBusy && app.Page == "a1" })
	app.Go("a2")
	app.Search.Query = "兔子"
	app.Go(PageSources)

	installNow(t, app, until, "owner/p")
	p := app.Sources.Get("p")
	if app.Src != p {
		t.Fatalf("shown %v", app.Src)
	}
	until(func() bool { return !app.NavBusy })
	app.SwitchSource(a)
	if app.Page != "a2" || app.Search.Query != "兔子" {
		t.Fatalf("back to a after installing: page %q, query %q", app.Page, app.Search.Query)
	}

	app.SwitchSource(p)
	app.Go(PageSources)
	app.Uninstall("p")
	if app.Src != source.Source(a) || app.Page != PageSources || app.Search.Query != "兔子" {
		t.Fatalf("after uninstalling: shown %v, page %q, query %q", app.Src, app.Page, app.Search.Query)
	}
	app.SwitchSource(a)
	if app.Page != "a2" {
		t.Fatalf("a's page after uninstalling: %q", app.Page)
	}
}

// At launch, an update waiting for the user is looked for again though
// a day has not passed; and one that cannot be looked at this time stays
// waiting.
func TestLaunchLooksForPendingUpdates(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0")
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	installNow(t, app, until, "owner/p")
	site.publish(t, "owner/p", "p", "1.1.0", "new.example.com")
	app.CheckUpdates(false)
	until(func() bool { return !app.Plugins.Checking })

	again, until2 := installApp(t, site, dir)
	again.checkUpdatesDue(false) // an hour on: not due
	if again.Plugins.Checking {
		t.Fatal("looked a second time within the day")
	}
	again.checkUpdatesDue(true)
	until2(func() bool { return !again.Plugins.Checking })
	if again.Plugins.Updates["p"] == nil {
		t.Fatal("not offered again at launch")
	}

	// The release cannot be had this time: it still waits.
	site.mu.Lock()
	site.index.Plugins[0].SHA256 = strings.Repeat("0", 64)
	site.mu.Unlock()
	again.CheckUpdates(false)
	until2(func() bool { return !again.Plugins.Checking })
	if got := again.Plugins.inst.Store.Pending()["p"]; got != "1.1.0" {
		t.Fatalf("pending after a failed look: %q", got)
	}
}

// A list of installed plugins that cannot be read is told, and nothing
// installs over it.
func TestBrokenListIsTold(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/p", "p", "1.0.0")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "plugins"), 0o700)
	os.WriteFile(filepath.Join(dir, "plugins", "installed.json"), []byte("{broken"), 0o600)
	app, until := installApp(t, site, dir)
	if app.Plugins.StoreErr == "" {
		t.Fatal("not told")
	}
	app.PrepareInstall("owner/p")
	until(func() bool { return app.Plugins.Offer != nil || app.Plugins.PrepareErr != "" })
	if app.Plugins.Offer != nil {
		app.ConfirmOffer()
		until(func() bool { return !app.Plugins.Installing })
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "plugins", "installed.json")); string(data) != "{broken" {
		t.Fatal("the list was overwritten")
	}
}

// A plugin from this computer: offered, installed as a copy bound to no
// repository, updated by installing it again, left out of the look for
// updates; uninstalled, its id installs from a repository.
func TestInstallFromThisComputer(t *testing.T) {
	site := newFakeSite(t)
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	st := &app.Plugins
	folder := devFolder(t, "mine")

	app.PrepareLocal(folder)
	if st.LocalBusy != filepath.Base(folder) || st.Preparing != "" {
		t.Fatalf("busy %q, preparing %q", st.LocalBusy, st.Preparing)
	}
	until(func() bool { return st.LocalBusy == "" })
	if st.Offer == nil || st.Offer.Local != folder || st.Offer.Listed {
		t.Fatalf("offer %+v, %q", st.Offer, st.LocalErr)
	}
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	p, ok := app.Src.(*plugin.Plugin)
	if !ok || p.Info().ID != "mine" || !app.IsInstalled(p) {
		t.Fatalf("shown %v, toast %q", app.Src, app.Toast)
	}
	if rec, _ := app.Installed("mine"); !rec.Local() || rec.From() != "来自本机" {
		t.Fatalf("record = %+v", rec)
	}

	// Installed again from the folder changed: an update in place, which
	// asks first as it reaches a new host.
	os.WriteFile(filepath.Join(folder, "plugin.json"), []byte(`{"id":"mine","name":"开发中","kind":"source","version":"0.0.2","apiVersion":1,"main":"index.js","permissions":{"network":["dev.example.com","new.example.com"]}}`), 0o644)
	app.PrepareLocal(folder)
	until(func() bool { return st.LocalBusy == "" })
	if st.Offer == nil || st.Offer.Installed != "0.0.1" || fmt.Sprint(st.Offer.Added) != "[new.example.com]" {
		t.Fatalf("update offer %+v, %q", st.Offer, st.LocalErr)
	}
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	if app.Src != source.Source(p) || p.Info().Version != "0.0.2" {
		t.Fatalf("after the update: %v %s", app.Src, p.Info().Version)
	}

	// The look for updates passes it by.
	app.CheckUpdates(true)
	until(func() bool { return !st.Checking })
	if app.Toast != "片源都是最新的" {
		t.Fatalf("check: %q", app.Toast)
	}

	// It loads at the next launch, though the folder is gone.
	os.RemoveAll(folder)
	again, _ := installApp(t, site, dir)
	if s := again.Sources.Get("mine"); s == nil || s.Info().Version != "0.0.2" {
		t.Fatalf("next launch: %v", s)
	}

	// Uninstalled, the id installs from a repository.
	app.Uninstall("mine")
	site.publish(t, "owner/mine", "mine", "1.0.0")
	installNow(t, app, until, "owner/mine")
	if rec, _ := app.Installed("mine"); rec.Repo != "owner/mine" {
		t.Fatalf("from the repository: %+v", rec)
	}
	// And then not from this computer.
	// The error shows where the folder was picked, not under the field
	// of repositories.
	app.PrepareLocal(devFolder(t, "mine"))
	until(func() bool { return st.LocalBusy == "" })
	if st.LocalErr != "已有同名的插件来自 owner/mine" || st.PrepareErr != "" {
		t.Fatalf("over a repository's: %q, %q", st.LocalErr, st.PrepareErr)
	}
}

// The index lists the id of a plugin from this computer while its dialog
// is open: confirming refuses it.
func TestConfirmLocalChecksTheIndexAgain(t *testing.T) {
	site := newFakeSite(t)
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.PrepareLocal(devFolder(t, "mine"))
	until(func() bool { return st.LocalBusy == "" })
	if st.Offer == nil {
		t.Fatalf("no offer: %q", st.LocalErr)
	}
	site.publish(t, "owner/mine", "mine", "1.0.0")
	st.Index = freshIndex(t, app)
	app.ConfirmOffer()
	if st.Offer != nil || app.Toast != "已有同名的插件来自 owner/mine" || len(app.InstalledList()) != 0 {
		t.Fatalf("offer %+v, toast %q", st.Offer, app.Toast)
	}
}

// A record of a plugin from this computer that does not load says to
// install it from there again.
func TestUnavailableLocal(t *testing.T) {
	site := newFakeSite(t)
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	st := &app.Plugins
	app.PrepareLocal(devFolder(t, "mine"))
	until(func() bool { return st.LocalBusy == "" })
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	rec := mustRec(t, app, "mine")
	os.WriteFile(filepath.Join(dir, "plugins", "installed", rec.File), []byte("broken"), 0o600)
	again, _ := installApp(t, site, dir)
	if u := again.unavailable("mine", "剧"); !u.Broken || !u.Local {
		t.Fatalf("unavailable = %+v", u)
	}
}

// A folder whose name is nothing but what cleaning takes out still shows
// as being checked, and keeps another install from starting meanwhile.
func TestLocalBusyHasAName(t *testing.T) {
	site := newFakeSite(t)
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	dir := filepath.Join(t.TempDir(), "‮​")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Skip(err)
	}
	app.PrepareLocal(dir)
	if st.LocalBusy != "所选的文件" || !st.Busy() {
		t.Fatalf("busy %q", st.LocalBusy)
	}
	until(func() bool { return st.LocalBusy == "" })
}

// One plugin is looked at for updates from its card: its card says how
// it went, and an update installs or waits as the daily look's do.
func TestCheckOneUpdate(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/test", "test", "1.0.0", "a.example.com")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	installNow(t, app, until, "owner/test")
	p := app.Sources.Get("test").(*plugin.Plugin)

	app.CheckUpdate("test")
	if st.Check["test"] != CheckBusy {
		t.Fatalf("checking: %v", st.Check["test"])
	}
	until(func() bool { return st.Check["test"] != CheckBusy })
	if st.Check["test"] != CheckLatest {
		t.Fatalf("up to date: %v", st.Check["test"])
	}

	site.publish(t, "owner/test", "test", "1.1.0", "a.example.com")
	app.CheckUpdate("test")
	until(func() bool { return st.Check["test"] != CheckBusy })
	if p.Info().Version != "1.1.0" || st.Check["test"] != 0 {
		t.Fatalf("an update to the same hosts: %s, %v", p.Info().Version, st.Check["test"])
	}

	site.publish(t, "owner/test", "test", "1.2.0", "a.example.com", "b.example.com")
	app.CheckUpdate("test")
	until(func() bool { return st.Check["test"] != CheckBusy })
	if p.Info().Version != "1.1.0" || st.Updates["test"] == nil || st.inst.Store.Pending()["test"] != "1.2.0" {
		t.Fatalf("an update to more hosts: %s, %+v, %v", p.Info().Version, st.Updates, st.inst.Store.Pending())
	}

	site.mu.Lock()
	delete(site.releases, "owner/test@1.2.0")
	site.mu.Unlock()
	app.CheckUpdate("test")
	until(func() bool { return st.Check["test"] != CheckBusy })
	if st.Check["test"] != CheckFailed {
		t.Fatalf("a check that fails: %v", st.Check["test"])
	}

	// The look at all of them starts afresh.
	app.CheckUpdates(false)
	if st.Check["test"] != 0 {
		t.Fatalf("the look at all keeps %v", st.Check["test"])
	}
	until(func() bool { return !st.Checking })
}

// With the index not read now, an update is still looked for on GitHub:
// the index only lists plugins.
func TestCheckOneUpdateWithAnOldIndex(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/test", "test", "1.0.0", "a.example.com")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	installNow(t, app, until, "owner/test")
	site.mu.Lock()
	site.down = true
	site.mu.Unlock()
	app.CheckUpdate("test")
	until(func() bool { return st.Check["test"] != CheckBusy })
	if st.Check["test"] != CheckLatest {
		t.Fatalf("up to date: %v", st.Check["test"])
	}
	if !st.IndexStale || st.IndexErr == "" {
		t.Fatalf("the index is not said to be old: stale %v, err %q", st.IndexStale, st.IndexErr)
	}
	site.publish(t, "owner/test", "test", "1.1.0", "a.example.com")
	app.CheckUpdate("test")
	until(func() bool { return st.Check["test"] != CheckBusy })
	if rec, _ := st.inst.Store.Get("test"); rec.Version != "1.1.0" {
		t.Fatalf("not updated: %v, %+v", st.Check["test"], rec)
	}
}

// A repository installed already, given again, shows its card.
func TestInstalledRepoShowsItsCard(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/test", "test", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	installNow(t, app, until, "owner/test")
	app.Go(PageHistory)
	app.Plugins.RepoOpen = true
	app.PrepareInstall("owner/test")
	if st := app.Plugins; app.Page != PageSources || st.Marked != "test" || st.RepoOpen || st.Preparing != "" {
		t.Fatalf("page %q, marked %q, dialog %v", app.Page, st.Marked, st.RepoOpen)
	}
}

// The dialog of a repository closed gives up its check: no dialog to
// install comes of it, and another check can start.
func TestCloseRepoDialogGivesUp(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/test", "test", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.OpenLink("ichiwa://install-plugin?repo=owner%2Ftest")
	if !st.RepoOpen || st.Preparing != "owner/test" {
		t.Fatalf("the link: dialog %v, checking %q", st.RepoOpen, st.Preparing)
	}
	app.CloseRepoDialog()
	if st.Preparing != "" {
		t.Fatal("still checking")
	}
	until(func() bool { return true })
	if st.Offer != nil || st.PrepareErr != "" {
		t.Fatalf("given up, it comes: %+v, %q", st.Offer, st.PrepareErr)
	}
	// One not from the dialog goes on as it closes.
	app.PrepareInstall("owner/test")
	app.CloseRepoDialog()
	until(func() bool { return st.Offer != nil || st.PrepareErr != "" })
	if st.Offer == nil {
		t.Fatalf("no offer: %q", st.PrepareErr)
	}
}

func TestNormalizeRepo(t *testing.T) {
	for _, in := range []string{"owner/repo", " https://github.com/owner/repo/ ", "github.com/owner/repo", "http://www.github.com/owner/repo.git", "owner/repo.git"} {
		if got := NormalizeRepo(in); got != "owner/repo" {
			t.Errorf("%q → %q", in, got)
		}
	}
}

// The dialog of a repository closed while the index is read leaves the
// index as it was: not said to be old, nor gone.
func TestCloseRepoDialogKeepsTheIndex(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "owner/test", "test", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.RefreshIndex(true)
	until(func() bool { return !st.IndexBusy })
	if st.Index == nil || st.IndexStale {
		t.Fatalf("the index: %v, stale %v", st.Index, st.IndexStale)
	}
	hold := make(chan struct{})
	site.mu.Lock()
	site.hold = hold
	site.mu.Unlock()
	defer close(hold)
	app.OpenLink("ichiwa://install-plugin?repo=owner%2Ftest")
	time.Sleep(100 * time.Millisecond) // the index asked for
	app.CloseRepoDialog()
	until(func() bool { return true })
	time.Sleep(100 * time.Millisecond)
	until(func() bool { return true })
	if st.Index == nil || st.IndexStale || st.IndexErr != "" {
		t.Fatalf("after giving up: index %v, stale %v, err %q", st.Index != nil, st.IndexStale, st.IndexErr)
	}
}
