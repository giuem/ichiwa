package app

import (
	"context"
	"errors"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// Plugins installed from GitHub (docs/plugin-design.md §13): the index of
// plugins, installing one from it, from owner/repo or from an
// ichiwa://install-plugin link, the daily look for updates, and
// uninstalling.

// UpdateInterval is how often installed plugins are looked at for
// updates.
const UpdateInterval = 24 * time.Hour

// indexFresh is how long an index read stays good enough to show.
const indexFresh = 10 * time.Minute

// InstallState is what the sources page shows of installing plugins.
type InstallState struct {
	inst *plugin.Installer

	// Index is the index last read, or saved from before; nil when
	// none was ever read. IndexStale tells it was not read just now,
	// IndexErr why, and IndexBusy that it is being read.
	Index      *plugin.Index
	IndexStale bool
	IndexErr   string
	IndexBusy  bool
	indexAt    time.Time

	// Repo is the field of owner/repo to install from.
	Repo string
	// Preparing is the repository being downloaded and checked, "" for
	// none; PrepareErr is why it failed.
	Preparing  string
	PrepareErr string
	// Offer is a plugin checked and waiting for the user to agree to
	// install it, or to update to it, which OfferOpen shows.
	Offer     *plugin.Offer
	OfferOpen bool
	// Installing tells the offer is being installed.
	Installing bool

	// Updates are the updates that reach new hosts, waiting for the
	// user, by id.
	Updates map[string]*plugin.Offer
	// Blocked are the installed plugins the index took off, by id.
	Blocked map[string]bool
	// LoadErr is why an installed plugin did not load, by id.
	LoadErr map[string]string
	// Checking tells updates are being looked for.
	Checking bool
}

func (app *App) indexPath() string { return filepath.Join(app.DataDir, "plugins", "index.json") }

// initInstalled loads the plugins installed, and the index saved.
func (app *App) initInstalled(f *plugin.Fetcher) {
	st := &app.Plugins
	st.inst = &plugin.Installer{Fetcher: f, Store: plugin.OpenStore(filepath.Join(app.DataDir, "plugins")), AppVersion: app.version}
	st.Updates, st.Blocked, st.LoadErr = map[string]*plugin.Offer{}, map[string]bool{}, map[string]string{}
	if data, err := os.ReadFile(app.indexPath()); err == nil {
		if idx, err := plugin.ParseIndex(data); err == nil {
			st.Index, st.IndexStale = idx, true
		}
	}
	for _, rec := range st.inst.Store.List() {
		pkg, err := st.inst.Store.Read(rec.ID, app.version)
		var p *plugin.Plugin
		if err == nil {
			p, err = plugin.New(pkg, app.pluginOptions())
		}
		if err != nil {
			log.Printf("plugins: %s: %v", rec.ID, err)
			st.LoadErr[rec.ID] = err.Error()
			continue
		}
		app.Sources.addInstalled(p)
	}
	app.markBlocked()
}

// Installed tells how the plugin id was installed, when it was.
func (app *App) Installed(id string) (plugin.Installed, bool) {
	if app.Plugins.inst == nil {
		return plugin.Installed{}, false
	}
	return app.Plugins.inst.Store.Get(id)
}

// InstalledList is every plugin installed, loaded or not.
func (app *App) InstalledList() []plugin.Installed {
	if app.Plugins.inst == nil {
		return nil
	}
	return app.Plugins.inst.Store.List()
}

// IsInstalled tells s is a plugin installed from GitHub.
func (app *App) IsInstalled(s source.Source) bool {
	return s != nil && app.Sources.installedSource(s.Info().ID) == s
}

// IconURL is the URL of the icon of an entry of the index.
func (app *App) IconURL(e *plugin.IndexEntry) string {
	if app.Plugins.inst == nil {
		return ""
	}
	return app.Plugins.inst.Fetcher.IconURL(e)
}

// markBlocked notes the installed plugins the index blocks.
func (app *App) markBlocked() {
	st := &app.Plugins
	clear(st.Blocked)
	for _, rec := range app.InstalledList() {
		if st.Index.Blocks(rec.Repo, rec.ID) {
			st.Blocked[rec.ID] = true
			delete(st.Updates, rec.ID)
		}
	}
}

// readIndex reads the index, or, when it cannot, takes the one saved;
// stale tells it did. It runs off the main thread.
func (app *App) readIndex(ctx context.Context) (idx *plugin.Index, stale bool, err error) {
	idx, data, err := app.Plugins.inst.Fetcher.FetchIndex(ctx)
	if err == nil {
		if app.DataDir != "" {
			_ = os.MkdirAll(filepath.Dir(app.indexPath()), 0o700)
			tmp := app.indexPath() + ".tmp"
			if os.WriteFile(tmp, data, 0o600) == nil {
				_ = os.Rename(tmp, app.indexPath())
			}
		}
		return idx, false, nil
	}
	log.Printf("plugins: index: %v", err)
	if saved, rerr := os.ReadFile(app.indexPath()); rerr == nil {
		if old, perr := plugin.ParseIndex(saved); perr == nil {
			return old, true, err
		}
	}
	if errors.Is(err, plugin.ErrIndexVersion) {
		return nil, true, err
	}
	return nil, true, plugin.ErrNoIndex
}

// setIndex takes an index read.
func (app *App) setIndex(idx *plugin.Index, stale bool, err error) {
	st := &app.Plugins
	st.IndexBusy = false
	if idx != nil {
		st.Index, st.IndexStale = idx, stale
		st.indexAt = time.Now()
		app.markBlocked()
	}
	st.IndexErr = ""
	if err != nil {
		st.IndexErr = err.Error()
	}
}

// RefreshIndex reads the index again, unless it was read a while ago
// or force says to.
func (app *App) RefreshIndex(force bool) {
	st := &app.Plugins
	if st.inst == nil || st.IndexBusy || !force && !st.IndexStale && time.Since(st.indexAt) < indexFresh {
		return
	}
	st.IndexBusy = true
	async(app, func() (indexRead, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		idx, stale, err := app.readIndex(ctx)
		return indexRead{idx, stale}, err
	}, func(r indexRead, err error) { app.setIndex(r.idx, r.stale, err) })
}

type indexRead struct {
	idx   *plugin.Index
	stale bool
}

// PrepareInstall downloads and checks the plugin of repo, and asks the
// user to agree to install it. A plugin installed already shows where it
// is listed.
func (app *App) PrepareInstall(repo string) {
	st := &app.Plugins
	repo = strings.TrimSpace(repo)
	repo = strings.TrimSuffix(strings.TrimPrefix(repo, "https://github.com/"), "/")
	if st.inst == nil || st.Preparing != "" || st.Installing {
		return
	}
	st.PrepareErr = ""
	if !plugin.ValidRepo(repo) {
		st.PrepareErr = plugin.ErrBadRepo.Error()
		return
	}
	if rec, ok := st.inst.Store.ByRepo(repo); ok && st.LoadErr[rec.ID] == "" {
		app.Toast = app.SourceName(rec.ID) + "已经装好了"
		return
	}
	st.Preparing = repo
	async(app, func() (*plugin.Offer, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		idx, stale, err := app.readIndex(ctx)
		app.dispatch(func() { app.setIndex(idx, stale, err) })
		if idx == nil {
			return nil, err
		}
		return st.inst.Prepare(ctx, idx, stale, repo)
	}, func(o *plugin.Offer, err error) {
		st.Preparing = ""
		if err != nil {
			st.PrepareErr = installErrText(err)
			return
		}
		st.Offer, st.OfferOpen = o, true
	})
}

// installErrText is what the user is told of a failed install.
func installErrText(err error) string {
	switch {
	case errors.Is(err, plugin.ErrIndexVersion):
		return "需要更新一集才能读插件列表"
	case errors.Is(err, context.DeadlineExceeded):
		return "下载超时，稍后再试"
	}
	return err.Error()
}

// CancelOffer turns down the plugin offered.
func (app *App) CancelOffer() {
	st := &app.Plugins
	if st.Installing {
		return
	}
	st.Offer, st.OfferOpen = nil, false
}

// ConfirmOffer installs the plugin offered, or updates to it, and shows
// a plugin newly installed.
func (app *App) ConfirmOffer() {
	st := &app.Plugins
	o := st.Offer
	if o == nil || st.Installing {
		return
	}
	st.Installing = true
	loaded := app.Sources.installedSource(o.Manifest().ID) != nil
	async(app, func() (*plugin.Plugin, error) {
		return app.apply(o)
	}, func(p *plugin.Plugin, err error) {
		st.Installing = false
		st.Offer, st.OfferOpen = nil, false
		if err != nil {
			app.Toast = "安装失败：" + installErrText(err)
			return
		}
		app.applied(o, p)
		if !loaded {
			app.SetSourceOn(p.Info().ID, true)
			app.UseSource(p)
		}
	})
}

// apply installs o and loads it: a plugin loaded already reloads in
// place, keeping its storage. When the plugin does not load, the
// version before is put back. It runs off the main thread.
func (app *App) apply(o *plugin.Offer) (*plugin.Plugin, error) {
	st := &app.Plugins
	id := o.Manifest().ID
	prev, had := st.inst.Store.Get(id)
	var prevZip []byte
	if had {
		prevZip, _ = os.ReadFile(filepath.Join(app.DataDir, "plugins", "installed", id+".zip"))
	}
	if err := st.inst.Install(o); err != nil {
		return nil, err
	}
	if p, ok := app.Sources.installedSource(id).(*plugin.Plugin); ok {
		if err := p.Reload(o.Package); err != nil {
			if prevZip != nil {
				_ = st.inst.Store.Put(prev, prevZip)
			}
			return nil, err
		}
		return p, nil
	}
	p, err := plugin.New(o.Package, app.pluginOptions())
	if err != nil {
		if prevZip != nil {
			_ = st.inst.Store.Put(prev, prevZip)
		} else {
			_ = st.inst.Store.Remove(id)
		}
		return nil, err
	}
	return p, nil
}

// applied takes a plugin installed or updated into the sources.
func (app *App) applied(o *plugin.Offer, p *plugin.Plugin) {
	st := &app.Plugins
	id := p.Info().ID
	delete(st.Updates, id)
	delete(st.LoadErr, id)
	fresh := app.Sources.installedSource(id) != source.Source(p)
	app.Sources.addInstalled(p)
	switch {
	case o.Installed == "":
		app.Toast = "已安装" + p.Info().Name
	default:
		app.Toast = p.Info().Name + "已更新到 " + p.Info().Version
	}
	// What it showed loads again from the new code.
	if app.Src != nil && app.Src.Info().ID == id {
		if fresh {
			app.useOnPage(p)
		} else {
			app.refreshSource()
		}
	} else {
		delete(app.kept, id)
	}
}

// ConfirmUpdate shows the update of the plugin id that reaches new
// hosts, for the user to agree to.
func (app *App) ConfirmUpdate(id string) {
	st := &app.Plugins
	if o := st.Updates[id]; o != nil && !st.Installing {
		st.Offer, st.OfferOpen = o, true
	}
}

// Uninstall removes the plugin id. Its records stay, and show its source
// as not available; its storage goes.
func (app *App) Uninstall(id string) {
	st := &app.Plugins
	if st.inst == nil {
		return
	}
	name := app.SourceName(id)
	if err := st.inst.Store.Remove(id); err != nil {
		app.Toast = "卸载失败：" + err.Error()
		return
	}
	s := app.Sources.installedSource(id)
	app.Sources.removeInstalled(id)
	delete(st.Updates, id)
	delete(st.Blocked, id)
	delete(st.LoadErr, id)
	if app.DataDir != "" {
		_ = os.RemoveAll(filepath.Join(app.DataDir, "plugins", "data", id))
	}
	if s != nil && app.Src == s {
		// A source of its id that is left, or another.
		back := app.Sources.Get(id)
		if back == nil || !app.SourceOn(id) {
			back = app.firstOn()
		}
		app.useOnPage(back)
	}
	delete(app.kept, id)
	app.Toast = "已卸载" + name + "，观看记录还在"
}

// CheckUpdates looks for updates of the installed plugins now: those
// that reach no new host install at once, the others wait for the user.
// manual says the user asked, who hears how it went.
func (app *App) CheckUpdates(manual bool) {
	st := &app.Plugins
	if st.inst == nil || st.Checking {
		return
	}
	st.Checking = true
	recs := app.InstalledList()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		idx, stale, err := app.readIndex(ctx)
		app.dispatch(func() { app.setIndex(idx, stale, err) })
		var found, failed int
		if idx != nil {
			for _, rec := range recs {
				o, err := st.inst.CheckUpdate(ctx, idx, rec)
				switch {
				case errors.Is(err, plugin.ErrBlocked):
				case err != nil:
					failed++
					log.Printf("plugins: update %s: %v", rec.ID, err)
				case o == nil:
				case len(o.Added) > 0:
					found++
					app.dispatch(func() { st.Updates[rec.ID] = o })
				default:
					found++
					p, err := app.apply(o)
					app.dispatch(func() {
						if err != nil {
							log.Printf("plugins: update %s: %v", rec.ID, err)
							return
						}
						app.applied(o, p)
						app.Toast = p.Info().Name + "已自动更新到 " + p.Info().Version
					})
				}
			}
			if !stale && failed == 0 {
				_ = st.inst.Store.SetChecked(time.Now())
			}
		}
		app.dispatch(func() {
			st.Checking = false
			if !manual {
				return
			}
			switch {
			case idx == nil:
				app.Toast = installErrText(err)
			case failed > 0:
				app.Toast = "有的片源检查更新失败，稍后再试"
			case found == 0:
				app.Toast = "片源都是最新的"
			}
		})
	}()
}

// watchUpdates looks for updates soon after launch and then every day.
func (app *App) watchUpdates() {
	time.Sleep(20 * time.Second)
	for {
		if time.Since(app.Plugins.inst.Store.Checked()) >= UpdateInterval {
			app.dispatch(func() { app.CheckUpdates(false) })
		}
		time.Sleep(time.Hour)
	}
}

// The link that opens the install of a plugin, from the website (§13).
const (
	LinkScheme    = "ichiwa"
	actionInstall = "install-plugin"
)

// OpenLink takes an ichiwa:// link: it never installs anything itself,
// but shows the install of the plugin for the user to agree to.
func (app *App) OpenLink(raw string) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, LinkScheme) {
		app.Toast = "链接不对"
		return
	}
	if u.Host != actionInstall {
		app.Toast = "需要更新一集才能打开这个链接"
		return
	}
	repo, ok := linkRepo(u.RawQuery)
	if !ok {
		app.Toast = "链接不对"
		return
	}
	app.CloseWatch()
	app.Go(PageSources)
	app.PrepareInstall(repo)
}

// linkRepo is the repo of a link's query: decoded once, given once, and
// owner/repo.
func linkRepo(query string) (string, bool) {
	var repos []string
	for _, kv := range strings.Split(query, "&") {
		k, v, _ := strings.Cut(kv, "=")
		if k != "repo" {
			continue
		}
		dv, err := url.QueryUnescape(v)
		if err != nil {
			return "", false
		}
		repos = append(repos, dv)
	}
	if len(repos) != 1 || !plugin.ValidRepo(repos[0]) {
		return "", false
	}
	return repos[0], true
}

// SortedIndex is the index's plugins to list: those of this host's kind
// first.
func (app *App) SortedIndex() []plugin.IndexEntry {
	idx := app.Plugins.Index
	if idx == nil {
		return nil
	}
	out := slices.Clone(idx.Plugins)
	slices.SortStableFunc(out, func(a, b plugin.IndexEntry) int {
		switch {
		case a.Installable() == b.Installable():
			return 0
		case a.Installable():
			return -1
		}
		return 1
	})
	return out
}
