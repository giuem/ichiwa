package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/giuem/ichiwa/internal/source"
)

const settingsJS = `export function navigation() {
  return { items: [{ id: "home", title: "首页" }, { id: "new:" + host.setting("server"), title: "最新" }] };
}
export function collection(req) { return { items: [{ kind: "media", id: req.id, title: req.id }] }; }
export function media() { return {}; }
export function play() { return {}; }
`

// settingsFolder is a plugin folder of the developer mode with a required
// server setting.
func settingsFolder(t *testing.T) string {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"s","name":"设置","kind":"source","version":"0.0.1","apiVersion":1,"main":"index.js",
"permissions":{"network":["{setting:server}"]},
"settings":[{"key":"server","label":"服务器","type":"url","required":true},{"key":"q","label":"清晰度","type":"select","options":[{"value":"","label":"自动"},{"value":"720","label":"720P"}]}]}`), 0o644)
	os.WriteFile(filepath.Join(dir, "index.js"), []byte(settingsJS), 0o644)
	return dir
}

// A source with a required setting not filled in calls nothing; a value
// kept loads its pages again from the first; a bad value is refused.
func TestSourceSettings(t *testing.T) {
	site := newFakeSite(t)
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	app.CacheDir = t.TempDir()
	if err := app.LoadDev(settingsFolder(t)); err != nil {
		t.Fatal(err)
	}
	defer app.UnloadDev()
	src := app.Dev.Plugin
	app.UseSource(src)
	until(func() bool { return !app.NavBusy })
	if !app.NeedsSetup(src) || app.NavCode != source.ErrSetup || app.Nav != nil {
		t.Fatalf("before setup: needs %v, code %q, nav %v", app.NeedsSetup(src), app.NavCode, app.Nav)
	}
	if len(app.SourceSettings("s")) != 2 {
		t.Fatalf("settings = %+v", app.SourceSettings("s"))
	}
	if _, err := app.SetSetting("s", "server", "nas.local"); err == nil {
		t.Fatal("a bad url was kept")
	}
	kept, err := app.SetSetting("s", "server", "http://192.168.1.10:8096/")
	if err != nil || kept != "http://192.168.1.10:8096" || app.Setting("s", "server") != kept {
		t.Fatalf("SetSetting = %q, %v", kept, err)
	}
	until(func() bool { return !app.NavBusy })
	if app.NeedsSetup(src) || len(app.Nav) != 2 || app.Nav[1].ID != "new:http://192.168.1.10:8096" || app.Page != "home" {
		t.Fatalf("after setup: nav %v, page %q", app.Nav, app.Page)
	}
	// The second page, then a change of the setting: back to the first,
	// with what was kept of the pages for the next launch gone.
	app.Go(app.Nav[1].ID)
	cs := app.Col(app.Page)
	app.Ensure(cs)
	until(func() bool { return cs.Results.Loaded })
	cache := feedCachePath(app.CacheDir, "s", app.Page)
	os.MkdirAll(filepath.Dir(cache), 0o755)
	os.WriteFile(cache, []byte(`{"items":[]}`), 0o644)
	// What a collection the app did not open since it launched kept goes
	// too.
	unopened := feedCachePath(app.CacheDir, "s", "never-opened")
	os.WriteFile(unopened, []byte(`{"items":[]}`), 0o644)
	if _, err := app.SetSetting("s", "server", "http://192.168.1.11:8096"); err != nil {
		t.Fatal(err)
	}
	if app.Nav != nil || app.Page != "" {
		t.Errorf("while it loads again: nav %v, page %q", app.Nav, app.Page)
	}
	if _, err := os.Stat(unopened); !os.IsNotExist(err) {
		t.Error("the list of a collection not opened stayed")
	}
	until(func() bool { return !app.NavBusy })
	if app.Page != "home" || app.Nav[1].ID != "new:http://192.168.1.11:8096" {
		t.Fatalf("after a change: page %q, nav %v", app.Page, app.Nav)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Error("the list kept for the next launch stayed")
	}
	// The same value again changes nothing.
	app.Go(app.Nav[1].ID)
	app.SetSetting("s", "server", "http://192.168.1.11:8096/")
	if app.NavBusy || app.Page == "home" {
		t.Error("the same value loaded the source again")
	}
	// A source not shown forgets what it showed.
	app.kept = map[string]*browse{"s": {page: "x"}}
	app.SetSetting("s", "q", "720")
	if app.kept["s"] != nil {
		t.Error("what a source showed stayed after its settings changed")
	}
	// The value is the plugin's data.
	if data, err := os.ReadFile(filepath.Join(dir, "plugins", "data", "s", "settings.json")); err != nil || len(data) == 0 {
		t.Fatalf("settings.json: %v", err)
	}
	app.OpenSettings("s")
	if st := app.Plugins; app.Page != PageSources || st.Marked != "s" || !st.MarkedDev || !st.Reveal || !st.FocusSetup || st.Tab != TabInstalled {
		t.Errorf("OpenSettings: page %q, marked %q, reveal %v, focus %v", app.Page, st.Marked, st.Reveal, st.FocusSetup)
	}
	// The sources page reads the index, which it saves: before the
	// folders go.
	until(func() bool { return !app.Plugins.IndexBusy })
}

// forgetHost is a host that keeps images, as the window does.
type forgetHost struct {
	testHost
	forgot *[]string
}

func (h forgetHost) ForgetImages(id string) { *h.forgot = append(*h.forgot, id) }

// A change of a source's settings lets go of the images it showed.
func TestForgetPagesForgetsImages(t *testing.T) {
	var forgot []string
	app := &App{Lib: testLibrary(t), Search: &searchState{}, CacheDir: t.TempDir(), host: forgetHost{testHost{done: make(chan func(), 8)}, &forgot}}
	app.forgetPages("s")
	if len(forgot) != 1 || forgot[0] != "s" {
		t.Fatalf("forgot %v", forgot)
	}
}
