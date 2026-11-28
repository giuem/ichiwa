package plugin

import (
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
)

// fakeGitHub serves releases as github.com does: the latest release
// redirects to its tag, a release's plugin.zip downloads.
type fakeGitHub struct {
	*httptest.Server
	mu       sync.Mutex
	latest   map[string]string            // repo → version
	releases map[string]map[string][]byte // repo → version → zip
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	g := &fakeGitHub{latest: map[string]string{}, releases: map[string]map[string][]byte{}}
	g.Server = httptest.NewTLSServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.Close)
	return g
}

func (g *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 4 || parts[2] != "releases" {
		http.NotFound(w, r)
		return
	}
	repo := parts[0] + "/" + parts[1]
	switch {
	case len(parts) == 4 && parts[3] == "latest":
		v, ok := g.latest[repo]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/"+repo+"/releases/tag/v"+v, http.StatusFound)
	case len(parts) == 6 && parts[3] == "download" && parts[5] == "plugin.zip":
		zip, ok := g.releases[repo][strings.TrimPrefix(parts[4], "v")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(zip)
	default:
		http.NotFound(w, r)
	}
}

// release publishes a plugin of id at version with hosts as the latest
// release of repo, and returns its zip.
func (g *fakeGitHub) release(t *testing.T, repo, id, version string, hosts ...string) []byte {
	t.Helper()
	net, _ := json.Marshal(hosts)
	man := fmt.Sprintf(`{"id":%q,"name":"插件 %s","kind":"source","version":%q,"apiVersion":1,"main":"index.js","license":"MIT","permissions":{"network":%s}}`, id, id, version, net)
	zip := makeZip(t, zipEntry{name: "plugin.json", body: man}, zipEntry{name: "index.js", body: stubJS})
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.releases[repo] == nil {
		g.releases[repo] = map[string][]byte{}
	}
	g.releases[repo][version] = zip
	g.latest[repo] = version
	return zip
}

// entry is the index entry of a release, as the index workflow writes it.
func entry(repo, id, version string, zip []byte) IndexEntry {
	sum := sha256.Sum256(zip)
	return IndexEntry{
		ID: id, Name: "插件 " + id, Kind: "source", Repo: repo, Version: version, APIVersion: 1,
		Network: []string{}, URL: ReleaseURL(repo, version), SHA256: hex.EncodeToString(sum[:]), Size: int64(len(zip)),
	}
}

func newInstaller(t *testing.T, g *fakeGitHub) *Installer {
	return &Installer{
		Fetcher: &Fetcher{Client: g.Client(), GitHub: g.URL},
		Store:   OpenStore(t.TempDir()),
	}
}

func TestParseIndex(t *testing.T) {
	good := entry("Some/Repo", "good", "1.0.0", []byte("zip"))
	bad := good
	bad.ID, bad.Repo, bad.URL = "bad", "some/other", "https://evil.example/plugin.zip"
	dup := good
	dup.ID = "dup" // the same repository again
	data, _ := json.Marshal(map[string]any{
		"version": 1, "generatedAt": "2026-12-01T04:00:00Z",
		"blocked": map[string]any{"repos": []string{"Bad/Repo"}, "ids": []string{"evil"}},
		"plugins": []any{good, bad, dup, "nonsense"},
		"future":  true,
	})
	idx, err := ParseIndex(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Plugins) != 1 || idx.Plugins[0].ID != "good" {
		t.Fatalf("plugins = %+v", idx.Plugins)
	}
	if idx.ByRepo("some/repo") == nil || idx.ByID("good") == nil || idx.ByID("bad") != nil {
		t.Error("lookups")
	}
	if !idx.Blocks("bad/REPO", "") || !idx.Blocks("x/y", "evil") || idx.Blocks("some/repo", "good") {
		t.Error("blocks")
	}
	if _, err := ParseIndex([]byte(`{"version":2,"plugins":"anything"}`)); !errors.Is(err, ErrIndexVersion) {
		t.Errorf("version 2: %v", err)
	}
	if _, err := ParseIndex([]byte(`{"plugins":[]}`)); err == nil {
		t.Error("no version read")
	}
}

func TestValidRepo(t *testing.T) {
	for _, s := range []string{"giuem/ichiwa-hongguo", "a/b", "A-1/x.y_z"} {
		if !ValidRepo(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", "a", "a/b/c", "-a/b", "a/..", "a/.", "a/b c", "a/b?x", "a/b%2f", "a/" + strings.Repeat("x", 101), strings.Repeat("a", 40) + "/b"} {
		if ValidRepo(s) {
			t.Errorf("%q taken", s)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	order := []string{"0.9.0", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1", "1.2.0", "1.10.0", "10.0.0"}
	for i := range order {
		for j := range order {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := CompareVersions(order[i], order[j]); got != want {
				t.Errorf("%s vs %s = %d", order[i], order[j], got)
			}
		}
	}
	if CompareVersions("1.0.0+a", "1.0.0+b") != 0 {
		t.Error("build metadata counted")
	}
}

func TestInstallFromIndex(t *testing.T) {
	g := newFakeGitHub(t)
	zip := g.release(t, "owner/good", "good", "1.0.0", "api.example.com")
	in := newInstaller(t, g)
	idx := &Index{Version: 1, Plugins: []IndexEntry{entry("owner/good", "good", "1.0.0", zip)}}
	// A newer release that the index does not list yet is not taken.
	g.release(t, "owner/good", "good", "1.1.0")

	o, err := in.Prepare(context.Background(), idx, false, "Owner/Good")
	if err != nil {
		t.Fatal(err)
	}
	if !o.Listed || o.Manifest().Version != "1.0.0" || o.Repo != "owner/good" || o.Installed != "" {
		t.Fatalf("offer = %+v", o)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	pkg, err := in.Store.Read("good", "")
	if err != nil || pkg.Manifest.Version != "1.0.0" {
		t.Fatalf("read back: %v", err)
	}
	if rec, _ := in.Store.Get("good"); rec.Repo != "owner/good" || len(rec.Network) != 1 || rec.InstalledAt.IsZero() {
		t.Fatalf("record = %+v", rec)
	}
}

func TestInstallRefusesWhatDoesNotMatchTheIndex(t *testing.T) {
	g := newFakeGitHub(t)
	zip := g.release(t, "owner/good", "good", "1.0.0")
	in := newInstaller(t, g)
	ctx := context.Background()

	e := entry("owner/good", "good", "1.0.0", zip)
	e.SHA256 = strings.Repeat("0", 64)
	if _, err := in.Prepare(ctx, &Index{Plugins: []IndexEntry{e}}, false, "owner/good"); !errors.Is(err, ErrMismatch) {
		t.Errorf("digest: %v", err)
	}
	// The index says another id than the package has.
	e = entry("owner/good", "other", "1.0.0", zip)
	if _, err := in.Prepare(ctx, &Index{Plugins: []IndexEntry{e}}, false, "owner/good"); !errors.Is(err, ErrMismatch) {
		t.Errorf("id: %v", err)
	}
	if _, err := in.Prepare(ctx, nil, false, "owner/good"); !errors.Is(err, ErrNoIndex) {
		t.Errorf("no index: %v", err)
	}
	if _, err := in.Prepare(ctx, &Index{}, false, "owner/../x"); !errors.Is(err, ErrBadRepo) {
		t.Errorf("bad repo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(in.Store.dir, "installed.json")); err == nil {
		t.Error("something was installed")
	}
}

func TestInstallRefusesBlocked(t *testing.T) {
	g := newFakeGitHub(t)
	g.release(t, "owner/bad", "bad", "1.0.0")
	g.release(t, "owner/fake", "hongguo", "1.0.0")
	in := newInstaller(t, g)
	ctx := context.Background()
	idx := &Index{Blocked: Blocked{Repos: []string{"owner/bad"}, IDs: []string{"bad"}}}
	if _, err := in.Prepare(ctx, idx, false, "OWNER/bad"); !errors.Is(err, ErrBlocked) {
		t.Errorf("by repo: %v", err)
	}
	g.release(t, "other/bad", "bad", "1.0.0")
	if _, err := in.Prepare(ctx, idx, false, "other/bad"); !errors.Is(err, ErrBlocked) {
		t.Errorf("by id: %v", err)
	}
	// An id the index has from another repository.
	hg := entry("giuem/ichiwa-hongguo", "hongguo", "1.0.0", []byte("zip"))
	if _, err := in.Prepare(ctx, &Index{Plugins: []IndexEntry{hg}}, false, "owner/fake"); err == nil || !strings.Contains(err.Error(), "giuem/ichiwa-hongguo") {
		t.Errorf("taken id: %v", err)
	}
}

func TestInstallUnlisted(t *testing.T) {
	g := newFakeGitHub(t)
	g.release(t, "owner/new", "new", "1.0.0")
	g.release(t, "owner/new", "new", "1.2.0", "a.example.com")
	in := newInstaller(t, g)
	o, err := in.Prepare(context.Background(), &Index{}, true, "owner/new")
	if err != nil {
		t.Fatal(err)
	}
	if o.Listed || !o.Stale || o.Manifest().Version != "1.2.0" {
		t.Fatalf("offer = %+v", o)
	}
	if _, err := in.Prepare(context.Background(), &Index{}, false, "owner/none"); err == nil {
		t.Error("a repository without releases")
	}
	// The tag must be the manifest's version.
	g.mu.Lock()
	g.releases["owner/new"]["2.0.0"] = g.releases["owner/new"]["1.2.0"]
	g.latest["owner/new"] = "2.0.0"
	g.mu.Unlock()
	if _, err := in.Prepare(context.Background(), &Index{}, false, "owner/new"); err == nil {
		t.Error("tag and version differ")
	}
}

func TestInstallRefusesBadPackages(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	man := `{"id":"evil","name":"x","kind":"source","version":"1.0.0","apiVersion":1,"main":"index.js"}`
	cases := map[string][]byte{
		"traversal": makeZip(t, zipEntry{name: "plugin.json", body: man}, zipEntry{name: "index.js", body: stubJS}, zipEntry{name: "../x.js", body: "x"}),
		"symlink":   makeZip(t, zipEntry{name: "plugin.json", body: man}, zipEntry{name: "index.js", body: stubJS}, zipEntry{name: "l", body: "/etc", mode: os.ModeSymlink | 0o777}),
		"case":      makeZip(t, zipEntry{name: "plugin.json", body: man}, zipEntry{name: "index.js", body: stubJS}, zipEntry{name: "Index.js", body: stubJS}),
		"exports":   makeZip(t, zipEntry{name: "plugin.json", body: man}, zipEntry{name: "index.js", body: "export const x = 1;"}),
		"big":       makeZip(t, zipEntry{name: "plugin.json", body: man}, zipEntry{name: "index.js", body: stubJS}, zipEntry{name: "a", body: strings.Repeat("a", MaxUnpackedBytes)}),
	}
	for name, zip := range cases {
		g.mu.Lock()
		g.releases["owner/evil"] = map[string][]byte{"1.0.0": zip}
		g.latest["owner/evil"] = "1.0.0"
		g.mu.Unlock()
		if _, err := in.Prepare(context.Background(), &Index{}, false, "owner/evil"); err == nil {
			t.Errorf("%s: installed", name)
		}
	}
}

func TestUpdates(t *testing.T) {
	g := newFakeGitHub(t)
	ctx := context.Background()
	zip := g.release(t, "owner/p", "p", "1.0.0", "a.example.com")
	in := newInstaller(t, g)
	idx := &Index{Plugins: []IndexEntry{entry("owner/p", "p", "1.0.0", zip)}}
	o, err := in.Prepare(ctx, idx, false, "owner/p")
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	rec, _ := in.Store.Get("p")
	if o, err := in.CheckUpdate(ctx, idx, rec); o != nil || err != nil {
		t.Fatalf("up to date: %+v, %v", o, err)
	}

	// The same hosts: nothing to ask.
	zip = g.release(t, "owner/p", "p", "1.1.0", "a.example.com")
	idx.Plugins[0] = entry("owner/p", "p", "1.1.0", zip)
	o, err = in.CheckUpdate(ctx, idx, rec)
	if err != nil || o == nil || len(o.Added) != 0 || o.Installed != "1.0.0" {
		t.Fatalf("1.1.0: %+v, %v", o, err)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	rec, _ = in.Store.Get("p")

	// A new host: the user is asked.
	zip = g.release(t, "owner/p", "p", "1.2.0", "a.example.com", "b.example.com")
	idx.Plugins[0] = entry("owner/p", "p", "1.2.0", zip)
	o, err = in.CheckUpdate(ctx, idx, rec)
	if err != nil || o == nil || len(o.Added) != 1 || o.Added[0] != "b.example.com" {
		t.Fatalf("1.2.0: %+v, %v", o, err)
	}

	// A broken release keeps the version installed.
	idx.Plugins[0].SHA256 = strings.Repeat("1", 64)
	if _, err := in.CheckUpdate(ctx, idx, rec); !errors.Is(err, ErrMismatch) {
		t.Fatalf("broken: %v", err)
	}
	if pkg, err := in.Store.Read("p", ""); err != nil || pkg.Manifest.Version != "1.1.0" {
		t.Fatalf("kept: %v", err)
	}

	// Blocked: no updates.
	idx.Blocked.IDs = []string{"p"}
	if _, err := in.CheckUpdate(ctx, idx, rec); !errors.Is(err, ErrBlocked) {
		t.Fatalf("blocked: %v", err)
	}

	// Taken off the index: from its releases.
	idx = &Index{}
	o, err = in.CheckUpdate(ctx, idx, rec)
	if err != nil || o == nil || o.Manifest().Version != "1.2.0" || o.Listed {
		t.Fatalf("unlisted: %+v, %v", o, err)
	}
}

func TestStoreBindsIDToRepo(t *testing.T) {
	s := OpenStore(t.TempDir())
	zip := makeZip(t, goodEntries()...)
	if err := s.Put(Installed{ID: "zipped", Repo: "a/b", Version: "1.0.0"}, zip); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(Installed{ID: "zipped", Repo: "c/d", Version: "1.0.0"}, zip); err == nil {
		t.Fatal("another repository replaced it")
	}
	if err := s.Put(Installed{ID: "zipped", Repo: "A/B", Version: "1.0.1"}, zip); err != nil {
		t.Fatal(err)
	}
	// What the store keeps survives a restart.
	s = OpenStore(s.dir)
	if rec, ok := s.Get("zipped"); !ok || rec.Version != "1.0.1" || rec.UpdatedAt.IsZero() {
		t.Fatalf("reopened: %+v", rec)
	}
	// A package changed on the disk is refused.
	os.WriteFile(s.zipPath("zipped"), append(zip, 0), 0o600)
	if _, err := s.Read("zipped", ""); err == nil {
		t.Error("a changed package loads")
	}
	if err := s.Remove("zipped"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("zipped"); ok {
		t.Error("still installed")
	}
	if _, err := os.Stat(s.zipPath("zipped")); err == nil {
		t.Error("the package is left")
	}
}

func TestStoreKeepsTheOldVersionWhenSavingFails(t *testing.T) {
	dir := t.TempDir()
	s := OpenStore(dir)
	old := makeZip(t, goodEntries()...)
	if err := s.Put(Installed{ID: "zipped", Repo: "a/b", Version: "1.0.0"}, old); err != nil {
		t.Fatal(err)
	}
	// The list cannot be written: a folder stands in the way of its
	// staging file.
	os.Mkdir(s.listPath()+".tmp", 0o700)
	os.WriteFile(filepath.Join(s.listPath()+".tmp", "x"), nil, 0o600)
	newer := makeZip(t, zipEntry{name: "plugin.json", body: strings.Replace(goodManifest, "1.0.0", "2.0.0", 1)}, zipEntry{name: "index.js", body: stubJS})
	if err := s.Put(Installed{ID: "zipped", Repo: "a/b", Version: "2.0.0"}, newer); err == nil {
		t.Fatal("saved")
	}
	pkg, err := s.Read("zipped", "")
	if err != nil || pkg.Manifest.Version != "1.0.0" {
		t.Fatalf("after the failure: %v", err)
	}
}

func TestLatestVersionNeverLeavesHTTPS(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("zip")) }))
	defer plain.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/plugin.zip", http.StatusFound)
	}))
	defer tls.Close()
	f := &Fetcher{Client: tls.Client(), GitHub: tls.URL}
	if _, err := f.Download(context.Background(), tls.URL+"/x"); err == nil {
		t.Error("followed a redirect to http")
	}
	if _, err := f.Download(context.Background(), plain.URL+"/x"); err == nil {
		t.Error("downloaded over http")
	}
}
