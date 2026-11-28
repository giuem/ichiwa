package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/giuem/ichiwa/internal/plugin"
)

const stubJS = `export function navigation() { return { items: [] }; }
export function collection() { return {}; }
export function media() { return {}; }
export function play() { return {}; }
export function search() { return {}; }
`

type fakeRepo struct {
	created time.Time
	private bool
	topic   bool
	gone    bool
	failing bool // its release answers 502
	version string
	zip     []byte
}

// fakeGitHub is the API and the downloads of github.com.
type fakeGitHub struct {
	repos      map[string]*fakeRepo
	searchDown bool
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/search/repositories" {
		if g.searchDown {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		var items []map[string]any
		for name, fr := range g.repos {
			if fr.topic && !fr.gone && !fr.private {
				items = append(items, map[string]any{"full_name": name, "created_at": fr.created})
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"total_count": len(items), "items": items})
		return
	}
	if rest, ok := strings.CutPrefix(path, "/repos/"); ok {
		parts := strings.SplitN(rest, "/", 3)
		fr := g.repos[parts[0]+"/"+parts[1]]
		if fr == nil || fr.gone {
			http.NotFound(w, r)
			return
		}
		if len(parts) == 2 {
			topics := []string{}
			if fr.topic {
				topics = append(topics, topic)
			}
			json.NewEncoder(w).Encode(map[string]any{"full_name": parts[0] + "/" + parts[1], "private": fr.private, "topics": topics})
			return
		}
		if fr.failing {
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
		if fr.zip == nil {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v" + fr.version, "published_at": "2026-11-30T09:12:00Z",
			"assets": []map[string]string{{"name": "plugin.zip"}},
		})
		return
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 6 && parts[5] == "plugin.zip" {
		if fr := g.repos[parts[0]+"/"+parts[1]]; fr != nil && "v"+fr.version == parts[4] {
			w.Write(fr.zip)
			return
		}
	}
	http.NotFound(w, r)
}

func pluginZip(t *testing.T, id, version string, icon []byte) []byte {
	t.Helper()
	man := map[string]any{"id": id, "name": "插件 " + id, "kind": "source", "version": version, "apiVersion": 1, "main": "index.js",
		"capabilities": []string{"search", "future"}}
	if icon != nil {
		man["icon"] = "icon.png"
	}
	manJSON, _ := json.Marshal(man)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string][]byte{"plugin.json": manJSON, "index.js": []byte(stubJS)}
	if icon != nil {
		files["icon.png"] = icon
	}
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write(body)
	}
	zw.Close()
	return buf.Bytes()
}

func squarePNG(t *testing.T, side int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := range side {
		img.Set(i, i, color.NRGBA{R: 255, A: 255})
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

type env struct {
	t   *testing.T
	g   *fakeGitHub
	cfg config
}

func newEnv(t *testing.T) *env {
	g := &fakeGitHub{repos: map[string]*fakeRepo{}}
	srv := httptest.NewTLSServer(g)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	return &env{t: t, g: g, cfg: config{
		Website:   filepath.Join(dir, "website"),
		Registry:  filepath.Join(dir, "registry.json"),
		Blocklist: filepath.Join(dir, "blocklist.json"),
		API:       srv.URL, GitHub: srv.URL, Client: srv.Client(),
		Now: time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC),
		Log: t.Logf,
	}}
}

func (e *env) publish(repo, id, version string, created int, icon []byte) {
	e.g.repos[repo] = &fakeRepo{created: time.Date(2026, 1, created, 0, 0, 0, 0, time.UTC), topic: true, version: version, zip: pluginZip(e.t, id, version, icon)}
}

func (e *env) run() *plugin.Index {
	e.t.Helper()
	if _, err := run(context.Background(), e.cfg); err != nil {
		e.t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(e.cfg.Website, "plugins.json"))
	if err != nil {
		e.t.Fatal(err)
	}
	idx, err := plugin.ParseIndex(data)
	if err != nil {
		e.t.Fatal(err)
	}
	return idx
}

func (e *env) registry() map[string]string {
	var m map[string]string
	data, _ := os.ReadFile(e.cfg.Registry)
	json.Unmarshal(data, &m)
	return m
}

func ids(idx *plugin.Index) string {
	var out []string
	for _, p := range idx.Plugins {
		out = append(out, p.ID+"@"+p.Repo+"@"+p.Version)
	}
	return strings.Join(out, " ")
}

func TestIndex(t *testing.T) {
	e := newEnv(t)
	os.MkdirAll(e.cfg.Website, 0o755)
	e.publish("giuem/ichiwa-hongguo", "hongguo", "1.0.0", 5, squarePNG(t, 512))
	e.publish("someone/fake-hongguo", "hongguo", "9.0.0", 1, nil) // older, but hongguo is preset
	e.publish("b/second", "dup", "1.0.0", 3, nil)
	e.publish("a/first", "dup", "1.0.0", 2, nil)
	e.publish("c/tie", "tie", "1.0.0", 4, nil)
	e.publish("C/Tie2", "tie", "1.0.0", 4, nil)
	idx := e.run()
	if got, want := ids(idx), "dup@a/first@1.0.0 hongguo@giuem/ichiwa-hongguo@1.0.0 tie@c/tie@1.0.0"; got != want {
		t.Fatalf("plugins = %s, want %s", got, want)
	}
	hg := idx.ByID("hongguo")
	if hg.Icon != "plugin-icons/hongguo.png" || hg.URL != plugin.ReleaseURL("giuem/ichiwa-hongguo", "1.0.0") || hg.Size == 0 {
		t.Errorf("hongguo = %+v", hg)
	}
	if strings.Join(hg.Capabilities, ",") != "search,future" || hg.Network == nil {
		t.Errorf("copied from the manifest: %+v", hg)
	}
	icon, err := os.ReadFile(filepath.Join(e.cfg.Website, "plugin-icons", "hongguo.png"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(icon)); err != nil || cfg.Width != 256 || cfg.Height != 256 {
		t.Errorf("icon: %+v, %v", cfg, err)
	}
	if r := e.registry(); r["dup"] != "a/first" || r["tie"] != "c/tie" || r["hongguo"] != "giuem/ichiwa-hongguo" {
		t.Errorf("registry = %v", r)
	}
	generated := idx.GeneratedAt

	// Nothing changed: the index is left as it was.
	e.cfg.Now = e.cfg.Now.Add(24 * time.Hour)
	if idx = e.run(); !idx.GeneratedAt.Equal(generated) {
		t.Errorf("rewritten with only the time changed")
	}

	// A new release that fails its checks, and one that cannot be read
	// now: both keep what the index had.
	e.g.repos["a/first"].version = "1.1.0" // the zip says 1.0.0
	e.g.repos["c/tie"].failing = true
	// The registry keeps an id for its repository, even when it leaves.
	delete(e.g.repos, "a/first")
	e.publish("b/second", "dup", "2.0.0", 3, nil)
	idx = e.run()
	if got, want := ids(idx), "dup@a/first@1.0.0 hongguo@giuem/ichiwa-hongguo@1.0.0 tie@c/tie@1.0.0"; got != want {
		t.Fatalf("after failures = %s, want %s", got, want)
	}

	// With every request answered, a repository that is gone leaves the
	// index; its id stays registered.
	e.g.repos["c/tie"].failing = false
	e.g.repos["c/tie"].topic = false
	idx = e.run()
	if got, want := ids(idx), "hongguo@giuem/ichiwa-hongguo@1.0.0"; got != want {
		t.Fatalf("after removal = %s, want %s", got, want)
	}
	if r := e.registry(); r["dup"] != "a/first" || r["tie"] != "c/tie" {
		t.Errorf("registry = %v", r)
	}

	// Blocking an id blocks its repository too, and drops its icon.
	os.WriteFile(e.cfg.Blocklist, []byte(`{"repos":[{"repo":"Evil/Repo","reason":"x"}],"ids":[{"id":"hongguo","reason":"test"}]}`), 0o644)
	idx = e.run()
	if len(idx.Plugins) != 0 || fmt.Sprint(idx.Blocked.Repos) != "[evil/repo giuem/ichiwa-hongguo]" || fmt.Sprint(idx.Blocked.IDs) != "[hongguo]" {
		t.Fatalf("blocked: %+v", idx)
	}
	if _, err := os.Stat(filepath.Join(e.cfg.Website, "plugin-icons", "hongguo.png")); err == nil {
		t.Error("the icon of a blocked plugin stays")
	}
}

func TestIndexKeepsEntriesWhenTheSearchFails(t *testing.T) {
	e := newEnv(t)
	e.publish("a/one", "one", "1.0.0", 1, nil)
	if idx := e.run(); len(idx.Plugins) != 1 {
		t.Fatal(ids(idx))
	}
	e.g.searchDown = true
	e.g.repos["a/one"].gone = true
	if idx := e.run(); len(idx.Plugins) != 1 {
		t.Fatalf("removed while the search was down: %s", ids(idx))
	}
}

func TestWebsiteIcon(t *testing.T) {
	if _, err := websiteIcon(squarePNG(t, 128)); err != nil {
		t.Error(err)
	}
	for name, data := range map[string][]byte{
		"small": squarePNG(t, 64),
		"huge":  squarePNG(t, 4100),
		"svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		"oblong": func() []byte {
			var b bytes.Buffer
			png.Encode(&b, image.NewGray(image.Rect(0, 0, 200, 128)))
			return b.Bytes()
		}(),
	} {
		if _, err := websiteIcon(data); err == nil {
			t.Errorf("%s taken", name)
		}
	}
}
