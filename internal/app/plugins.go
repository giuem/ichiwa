package app

import (
	"context"
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/giuem/ichiwa/internal/media"
	"github.com/giuem/ichiwa/internal/netguard"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// The sources the app knows: the plugins installed from GitHub and a
// plugin loaded from a folder in the developer mode (docs/plugin-design.md
// §13), which the sidebar's switcher shows and the sources page manages.

// registry holds the loaded sources: the plugins installed, and the
// developer mode's plugin, which stands in for an installed one of its id
// while it is loaded. The media manager and the posters read it from
// their goroutines.
type registry struct {
	mu        sync.Mutex
	installed []source.Source
	Dev       source.Source
	// guard checks where images not of a loaded plugin go; nil uses the
	// system resolver.
	guard   *netguard.Guard
	guarded *http.Client
	// off are the sources turned off, a copy of Library.Off for the
	// goroutines that download images.
	off map[string]bool
}

// setOff keeps a copy of the sources turned off.
func (r *registry) setOff(off map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.off = maps.Clone(off)
}

// isOff reports whether the source id is turned off.
func (r *registry) isOff(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.off[id]
}

func (r *registry) Get(id string) source.Source {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Dev != nil && r.Dev.Info().ID == id {
		return r.Dev
	}
	for _, s := range r.installed {
		if s.Info().ID == id {
			return s
		}
	}
	return nil
}

// All returns the sources to choose from: the plugins installed, and the
// developer mode's plugin in place of the one of its id, or last.
func (r *registry) All() []source.Source {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := slices.Clone(r.installed)
	if r.Dev != nil {
		if i := slices.IndexFunc(out, func(s source.Source) bool { return s.Info().ID == r.Dev.Info().ID }); i >= 0 {
			out[i] = r.Dev
		} else {
			out = append(out, r.Dev)
		}
	}
	return out
}

// Add adds a source as if installed, replacing one of the same id: for
// the tests, and for the plugins installed.
func (r *registry) Add(s source.Source) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := s.Info().ID
	if i := slices.IndexFunc(r.installed, func(o source.Source) bool { return o.Info().ID == id }); i >= 0 {
		r.installed[i] = s
		return
	}
	r.installed = append(r.installed, s)
}

// installedSource is the installed plugin id, nil when there is none.
func (r *registry) installedSource(id string) source.Source {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.installed {
		if s.Info().ID == id {
			return s
		}
	}
	return nil
}

// removeInstalled takes the installed plugin id away.
func (r *registry) removeInstalled(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.installed = slices.DeleteFunc(r.installed, func(s source.Source) bool { return s.Info().ID == id })
}

// setDev sets the developer mode's plugin; nil unloads it, and a source
// of its id comes back.
func (r *registry) setDev(s source.Source) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Dev = s
}

// mediaPolicy is what a source's media may reach: a plugin only its
// hosts, an unknown source nothing.
func (r *registry) mediaPolicy(id string) media.Policy {
	if s := r.Get(id); s != nil {
		return media.PolicyFor(s)
	}
	return media.Policy{}
}

// ImageRoute picks how to download an image of the source sourceID:
// through that plugin, when its policy reaches the image (the user's
// server of its settings included), with the headers of its
// requestHeaders for images and none of its cookies. Any other image (of
// a source not loaded now, or not where its plugin may go) goes through
// the guard without any plugin's headers: to any host, but never to this
// machine or its network, every redirect included. An image is never
// sent with the headers or the servers of another plugin than the one
// that gave it, nor of a source turned off.
func (r *registry) ImageRoute(sourceID, raw string) *http.Client {
	if p, ok := r.Get(sourceID).(*plugin.Plugin); ok && sourceID != "" && !r.isOff(sourceID) {
		if u, err := url.Parse(raw); err == nil && p.Policy().AllowsURL(u) {
			return p.ImageClient()
		}
	}
	return r.guardedClient()
}

// guardedClient downloads what no plugin vouches for.
func (r *registry) guardedClient() *http.Client {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.guarded == nil {
		r.guarded = &http.Client{
			Transport: r.guard.Transport(),
			CheckRedirect: netguard.CheckRedirect(func(u *url.URL) bool {
				return (u.Scheme == "http" || u.Scheme == "https") && u.User == nil
			}),
		}
	}
	return r.guarded
}

// devState is the developer mode: a plugin folder, loaded and watched.
type devState struct {
	Dir    string
	Plugin *plugin.Plugin
	Err    string
	stop   context.CancelFunc
	// LogGen counts the lines of the plugin's log, to redraw them.
	LogGen int
}

// devSettings is what the developer mode keeps between launches.
type devSettings struct {
	Dir string `json:"dir,omitempty"`
	// Current is the source an earlier version showed, which the
	// library keeps now.
	Current string `json:"current,omitempty"`
	Env     bool   `json:"-"` // Dir comes from ICHIWA_PLUGIN_DIR
}

func (app *App) devSettingsPath() string {
	return filepath.Join(app.DataDir, "plugins", "dev.json")
}

func (app *App) loadDevSettings() devSettings {
	var s devSettings
	if data, err := os.ReadFile(app.devSettingsPath()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	// For trying a plugin from the command line, as the tour does.
	if dir := os.Getenv("ICHIWA_PLUGIN_DIR"); dir != "" {
		s.Dir, s.Env = dir, true
	}
	return s
}

func (app *App) SaveDevSettings() {
	if app.DataDir == "" {
		return
	}
	s := devSettings{Dir: app.Dev.Dir}
	path := app.devSettingsPath()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	data, _ := json.Marshal(s)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Printf("plugins: %v", err)
	}
}

func (app *App) pluginOptions() plugin.Options {
	return plugin.Options{
		AppVersion: app.version,
		Locale:     app.locale,
		DataDir:    filepath.Join(app.DataDir, "plugins", "data"),
	}
}

// loadDev loads the plugin folder dir in the developer mode and watches
// it, replacing a folder loaded before. A folder that does not load is
// watched still, and loads once it is fixed. It runs on the main thread.
func (app *App) LoadDev(dir string) error {
	app.UnloadDev()
	ctx, cancel := context.WithCancel(context.Background())
	app.Dev.Dir, app.Dev.stop = dir, cancel
	from := plugin.MarkFolder(dir) // before it reads: no change goes unseen
	p, err := plugin.Open(dir, app.pluginOptions())
	if err != nil {
		app.Dev.Err = err.Error()
		plugin.WatchFolder(ctx, dir, from, 0, func() {
			app.dispatch(func() {
				if ctx.Err() != nil || app.Dev.Plugin != nil {
					return
				}
				app.RetryDev()
			})
		})
		app.SaveDevSettings()
		return err
	}
	app.Dev.Plugin, app.Dev.Err = p, ""
	app.Sources.setDev(p)
	p.WatchDir(ctx, dir, from, 0, func(err error) {
		app.dispatch(func() {
			if app.Dev.Plugin != p {
				return
			}
			app.reloaded(p, err)
		})
	})
	var redraw throttle
	stopLogs := p.Logs().Watch(func(plugin.LogEntry) {
		redraw.poke(logRedraw, func() { app.dispatch(func() { app.Dev.LogGen++ }) })
	})
	go func() { <-ctx.Done(); stopLogs() }()
	// It stands in for the installed plugin of its id, if that is shown.
	if app.Src != nil && app.Src != source.Source(p) && app.Src.Info().ID == p.Info().ID {
		app.useOnPage(p)
	}
	app.SaveDevSettings()
	return nil
}

// retryDev loads the developer mode's folder again after it failed to
// load, and shows the plugin once it does.
func (app *App) RetryDev() {
	if err := app.LoadDev(app.Dev.Dir); err != nil {
		app.Toast = "插件加载失败：" + err.Error()
		return
	}
	if p := app.Dev.Plugin; app.SourceOn(p.Info().ID) && app.Src != source.Source(p) {
		app.useOnPage(p)
	}
	app.Toast = "已加载插件 " + app.Dev.Plugin.Info().Name
}

// useOnPage shows s afresh, staying on the app's page shown, as the
// sources page the developer mode works from. The source shown before
// keeps where the user left it.
func (app *App) useOnPage(s source.Source) {
	page := app.Page
	app.stash()
	app.UseSource(s)
	if appPage(page) {
		app.Page, app.Lib.Page = page, page
	}
}

// reloadDev is the menu's reload: the plugin loaded reloads in place, and
// keeps the code it ran when the folder does not load; a folder that did
// not load, or whose plugin changed its id, loads anew.
func (app *App) ReloadDev() {
	p := app.Dev.Plugin
	if p == nil {
		app.RetryDev()
		return
	}
	if pkg, err := plugin.ReadDir(app.Dev.Dir, app.version); err == nil && pkg.Manifest.ID != p.Info().ID {
		app.RetryDev()
		return
	}
	app.reloaded(p, p.ReloadDir(app.Dev.Dir))
}

// reloaded tells how a reload of the developer mode's plugin went, and
// loads the pages of the plugin again when it is shown.
func (app *App) reloaded(p *plugin.Plugin, err error) {
	if err != nil {
		app.Toast = "插件重新加载失败，仍在用之前的版本，详见插件日志"
		return
	}
	app.Toast = "插件已重新加载"
	app.retryAccount(p) // an account() that failed may work now
	// The navigation and pages may have changed: they load again, now
	// or when it shows.
	if app.Src == source.Source(p) {
		app.refreshSource()
	} else {
		delete(app.kept, p.Info().ID)
	}
}

// logRedraw is how often at most the log page redraws as lines come.
const logRedraw = 200 * time.Millisecond

// throttle runs a function once a while after it is poked, however
// often it is poked meanwhile.
type throttle struct{ pending atomic.Bool }

func (t *throttle) poke(after time.Duration, fn func()) {
	if t.pending.Swap(true) {
		return
	}
	time.AfterFunc(after, func() {
		t.pending.Store(false)
		fn()
	})
}

// unloadDev stops the developer mode's plugin. When the app showed it,
// it goes back to the installed plugin it stood in for, or to another
// source.
func (app *App) UnloadDev() {
	p := app.Dev.Plugin
	if app.Dev.stop != nil {
		app.Dev.stop()
	}
	app.Dev = devState{}
	if p == nil {
		return
	}
	app.Sources.setDev(nil)
	if app.Src == source.Source(p) {
		// The installed plugin it stood in for, or another.
		back := app.Sources.Get(p.Info().ID)
		if back == nil || !app.SourceOn(back.Info().ID) {
			back = app.firstOn()
		}
		// Another source shows where the user left it.
		app.switchOnPage(back)
	}
	delete(app.kept, p.Info().ID)
}

// refreshSource loads the pages of the source shown again, as a plugin
// reloaded, keeping the page shown when its navigation still has it and
// the player open.
func (app *App) refreshSource() { app.reloadSource(false) }

// reloadSource loads the pages of the source shown again, as
// refreshSource, but from the first item of its navigation when first.
func (app *App) reloadSource(first bool) {
	app.leaveSource()
	app.eachFeed((*Feed).reset) // what comes back for the pages dropped is dropped
	app.cols = map[string]*Collection{}
	// What is typed in the search, and where the focus goes, stay: the
	// user may have gone to the search as the reload came.
	was := app.Search
	app.Search = &searchState{Query: was.Query, Focus: was.Focus}
	app.Stack = nil
	app.warmed = false
	app.reloadNav(first)
}

// reloadNav loads the navigation of the source shown again, keeping the
// page shown when the navigation still has it, or going to its first
// item when first, showing nothing of the old one meanwhile.
func (app *App) reloadNav(first bool) {
	src, page := app.Src, app.Page
	if first {
		// Nothing of what it showed stays while it loads: its items
		// may be gone with the settings that showed them. The search,
		// as the app's pages, stays.
		app.Nav, app.NavErr, app.NavCode = nil, "", ""
		if !appPage(app.Page) && app.Page != PageSearch {
			app.Page = ""
		}
	}
	ctx := app.srcContext()
	app.NavBusy = true
	async(app, func() ([]source.NavItem, error) {
		return src.Navigation(ctx)
	}, func(nav []source.NavItem, err error) {
		if app.Src != src || ctx.Err() != nil {
			return
		}
		app.NavBusy = false
		if err != nil {
			app.NavErr, app.NavCode = errText(err), source.CodeOf(err)
			return
		}
		app.Nav, app.NavErr, app.NavCode = nav, "", ""
		if first {
			// From its first page, unless the user went to another,
			// or the search, as it reloaded: one it still has.
			want := ternary(app.Page == PageSearch, PageSearch, page)
			app.srcPage = startPage(nav, want, app.HasCap(source.CapSearch))
			if !appPage(app.Page) {
				app.Page, app.Lib.Page = app.srcPage, app.srcPage
			}
			return
		}
		if appPage(page) || page == PageSearch {
			return
		}
		for _, it := range nav {
			if it.ID == page {
				return
			}
		}
		app.Page = startPage(nav, "", false)
		app.srcPage = app.Page
	})
}

// loadNav loads the navigation of the source shown.
func (app *App) LoadNav() {
	src := app.Src
	if src == nil {
		return
	}
	app.retryAccount(src)
	ctx := app.srcContext()
	app.NavBusy = true
	async(app, func() ([]source.NavItem, error) {
		return src.Navigation(ctx)
	}, func(nav []source.NavItem, err error) {
		if app.Src != src || ctx.Err() != nil {
			return
		}
		app.NavBusy = false
		if err != nil {
			app.NavErr, app.NavCode = errText(err), source.CodeOf(err)
			return
		}
		app.Nav, app.NavCode = nav, ""
		if app.Page == "" {
			app.Page = startPage(nav, app.srcPage, app.HasCap(source.CapSearch))
			app.srcPage, app.Lib.Page = app.Page, app.Page
		}
	})
}

// HasLog tells s keeps a log: it is a plugin.
func HasLog(s source.Source) bool {
	_, ok := s.(*plugin.Plugin)
	return ok
}

// LogLines is the last n lines of the log of the source id, and whether
// it keeps one.
func (app *App) LogLines(id string, n int) ([]string, bool) {
	p, ok := app.Sources.Get(id).(*plugin.Plugin)
	if !ok {
		return nil, false
	}
	var lines []string
	for _, e := range p.Logs().Tail(n) {
		// An entry may hold several lines; the last ones show.
		lines = append(lines, strings.Split(e.String(), "\n")...)
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, true
}
