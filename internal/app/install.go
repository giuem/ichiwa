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

	"github.com/giuem/ichiwa/internal/library"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// Plugins installed (docs/plugin-design.md §13): the index of plugins,
// installing one from it, from owner/repo, from an
// ichiwa://install-plugin link or from this computer, the daily look for
// updates, and uninstalling.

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
	// prepareGen counts the checks of repositories, prepareStop stops
	// the one under way, and prepareDialog tells it shows in the dialog
	// of a repository, which closed, gives it up.
	prepareGen    int
	prepareStop   context.CancelFunc
	prepareDialog bool
	// LocalBusy is the name of the folder or zip file from this
	// computer being checked, "" for none; LocalErr is why it failed.
	// They show where it was picked, apart from the repository's.
	LocalBusy string
	LocalErr  string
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
	// StoreErr tells the list of installed plugins could not be read,
	// and nothing installs or uninstalls meanwhile.
	StoreErr string

	// Tab is the part of the sources page shown, TabInstalled or
	// TabDiscover. Choosing one adds no step to go back through.
	Tab int
	// RepoOpen shows the dialog that installs from a repository.
	RepoOpen bool
	// Marked is the plugin the Installed tab rings in the accent, just
	// installed or whose settings were asked for, until the user leaves
	// the page. Reveal tells its card is still to scroll into view, and
	// FocusSetup that its first required setting not filled in is still
	// to take the focus.
	Marked     string
	Reveal     bool
	FocusSetup bool
	// MarkedDev tells the card marked is the developer mode's plugin's,
	// not that of the installed one of the same id behind it.
	MarkedDev bool
	// Check is what checking one plugin for updates came to, by id.
	Check map[string]CheckResult
	// UpdateErr is why updating a plugin failed, by id.
	UpdateErr map[string]string
}

// The parts of the sources page.
const (
	TabInstalled = iota
	TabDiscover
)

// CheckResult is what checking one plugin for updates came to.
type CheckResult int

const (
	CheckBusy CheckResult = iota + 1
	CheckLatest
	CheckFailed
)

// SetTab shows the part tab of the sources page in place of the one
// shown: going back still leaves the page. The plugin marked is no
// longer.
func (app *App) SetTab(tab int) {
	st := &app.Plugins
	if st.Tab != tab {
		st.Tab = tab
		st.Marked, st.Reveal, st.FocusSetup = "", false, false
	}
	if tab == TabDiscover {
		app.RefreshIndex(false)
	}
}

// ShowPlugin shows the card of the plugin id on the sources page's
// Installed tab, from wherever the user is: scrolled to and ringed, and
// with setup, its first required setting not filled in focused.
func (app *App) ShowPlugin(id string, setup bool) {
	if app.Page != PageSources || app.Watch != nil || len(app.Stack) > 0 {
		app.Go(PageSources)
	}
	app.LogOf = ""
	st := &app.Plugins
	st.Tab = TabInstalled
	st.Marked, st.Reveal, st.FocusSetup = id, true, setup
	st.MarkedDev = false
}

// OpenSettings goes to the settings of the source id on the sources page,
// its card scrolled to and ringed, its first required setting not filled
// in focused: where a setup error points (§10, §14). It is the card of
// the plugin in use: the developer mode's, when it stands in for the
// installed one.
func (app *App) OpenSettings(id string) {
	app.ShowPlugin(id, true)
	app.Plugins.MarkedDev = app.Dev.Plugin != nil && app.Dev.Plugin.Info().ID == id
}

// PackagePath is where the package of the installed plugin id is, ""
// when it is not installed.
func (app *App) PackagePath(id string) string {
	if app.Plugins.inst == nil {
		return ""
	}
	return app.Plugins.inst.Store.Path(id)
}

func (app *App) indexPath() string { return filepath.Join(app.DataDir, "plugins", "index.json") }

// initInstalled loads the plugins installed, and the index saved.
func (app *App) initInstalled(f *plugin.Fetcher) {
	st := &app.Plugins
	if f.Index == "" {
		f.Index = plugin.DevIndex(app.version)
	}
	st.inst = &plugin.Installer{Fetcher: f, Store: plugin.OpenStore(filepath.Join(app.DataDir, "plugins")), AppVersion: app.version}
	if store := st.inst.Store; store.Broken != "" {
		log.Printf("plugins: installed.json: %s", store.Broken)
		if store.ReadOnly() {
			st.StoreErr = "装好的片源列表读不出来，暂时不能安装、更新或卸载。重启一集再试；还不行请到 GitHub 反馈。"
		} else {
			app.Toast = "装好的片源列表坏了，已从备份恢复"
		}
	}
	st.Updates, st.Blocked, st.LoadErr = map[string]*plugin.Offer{}, map[string]bool{}, map[string]string{}
	st.Check, st.UpdateErr = map[string]CheckResult{}, map[string]string{}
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
			st.LoadErr[rec.ID] = installErrText(err)
			continue
		}
		app.Sources.Add(p)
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

// InstalledSource is the installed plugin id when it loaded, nil when
// it did not.
func (app *App) InstalledSource(id string) source.Source { return app.Sources.installedSource(id) }

// InstalledShown tells the installed plugin id loaded and is the source
// of its id, not behind the developer mode's plugin.
func (app *App) InstalledShown(id string) bool {
	s := app.Sources.installedSource(id)
	return s != nil && app.Sources.Get(id) == s
}

// IsInstalled tells s is a plugin installed, not the developer mode's.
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
			app.saveIndex(data)
		}
		return idx, false, nil
	}
	log.Printf("plugins: index: %v", describe(err))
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

// saveIndex keeps the index read, for when it cannot be read: written to
// a file of its own and renamed, as several reads may save at once.
func (app *App) saveIndex(data []byte) {
	dir := filepath.Dir(app.indexPath())
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	f, err := os.CreateTemp(dir, "index.json.*.tmp")
	if err != nil {
		return
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), app.indexPath())
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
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
	// An install that failed for want of the index can be tried now: its
	// error goes, and the one the app asked for by itself is asked again.
	if idx != nil && !stale && st.PrepareErr == installErrText(plugin.ErrNoIndex) {
		st.PrepareErr = ""
		if st.preparing() == "" && st.Offer == nil {
			app.AskLegacy()
		}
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
func (app *App) PrepareInstall(repo string) { app.prepareInstall(repo, false) }

// prepareInstall is PrepareInstall; quiet tells nothing of how it goes
// but the dialog, as when the app asks by itself.
func (app *App) prepareInstall(repo string, quiet bool) {
	st := &app.Plugins
	repo = NormalizeRepo(repo)
	if st.inst == nil {
		return
	}
	// One install at a time: a link may come while the user looks at
	// the dialog of another plugin, and must not replace it.
	if st.Offer != nil || st.Installing {
		app.Toast = "先处理正在确认的片源"
		return
	}
	if name := st.preparing(); name != "" {
		app.Toast = "正在检查 " + name + "，稍等"
		return
	}
	st.PrepareErr = ""
	if !plugin.ValidRepo(repo) {
		st.PrepareErr = plugin.ErrBadRepo.Error()
		app.Toast = st.PrepareErr
		return
	}
	if rec, ok := st.inst.Store.ByRepo(repo); ok && app.Sources.installedSource(rec.ID) != nil {
		if st.Blocked[rec.ID] {
			app.Toast = app.SourceName(rec.ID) + "已被移出插件列表，建议卸载"
		} else {
			app.Toast = app.SourceName(rec.ID) + "已经装好了"
		}
		// Its card shows instead (§13).
		st.RepoOpen = false
		app.ShowPlugin(rec.ID, false)
		return
	}
	st.Preparing = repo
	if !quiet {
		app.Toast = "正在检查 " + repo + "…"
	}
	st.prepareGen++
	gen := st.prepareGen
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	st.prepareStop, st.prepareDialog = cancel, st.RepoOpen
	async(app, func() (*plugin.Offer, error) {
		defer cancel()
		idx, stale, err := app.readIndex(ctx)
		if errors.Is(ctx.Err(), context.Canceled) {
			// Given up: the index is as good as it was, not old.
			return nil, ctx.Err()
		}
		app.dispatch(func() { app.setIndex(idx, stale, err) })
		if idx == nil {
			return nil, err
		}
		return st.inst.Prepare(ctx, idx, stale, repo)
	}, func(o *plugin.Offer, err error) {
		if st.prepareGen != gen {
			return // given up
		}
		st.Preparing, st.prepareStop, st.prepareDialog = "", nil, false
		if err != nil {
			st.PrepareErr = installErrText(err)
			if !quiet {
				app.Toast = "没装上：" + st.PrepareErr
			}
			return
		}
		if st.Offer != nil || st.Installing {
			return // another dialog came first
		}
		st.Offer, st.OfferOpen = o, true
		st.RepoOpen = false
		if o.Manifest().ID == library.LegacySource && !app.Lib.LegacyAsked {
			app.Lib.LegacyAsked = true
			app.Lib.MarkDirty()
		}
	})
}

// NormalizeRepo is a repository as typed, as owner/repo: its address
// on GitHub, with or without its scheme, a trailing "/" or ".git", is
// taken too.
func NormalizeRepo(s string) string {
	s = strings.TrimSpace(s)
	for _, prefix := range []string{"https://", "http://"} {
		s = strings.TrimPrefix(s, prefix)
	}
	s = strings.TrimPrefix(strings.TrimPrefix(s, "www."), "github.com/")
	s = strings.TrimSuffix(s, "/")
	return strings.TrimSuffix(s, ".git")
}

// CloseRepoDialog closes the dialog of a repository, and gives up the
// check it shows: no dialog to install comes of it.
func (app *App) CloseRepoDialog() {
	st := &app.Plugins
	st.RepoOpen = false
	if st.prepareDialog && st.Preparing != "" {
		st.prepareStop()
		st.prepareGen++
		st.Preparing, st.prepareStop = "", nil
	}
	st.prepareDialog = false
}

// PrepareLocal reads and checks the plugin of the folder or zip file at
// path, from this computer, and asks the user to agree to install it, or
// to update the one installed from this computer to it (§13). The index
// is read to check what it blocks, but installing does not need it.
func (app *App) PrepareLocal(path string) {
	st := &app.Plugins
	if st.inst == nil || path == "" {
		return
	}
	if st.Offer != nil || st.Installing {
		app.Toast = "先处理正在确认的片源"
		return
	}
	if name := st.preparing(); name != "" {
		app.Toast = "正在检查 " + name + "，稍等"
		return
	}
	st.LocalErr = ""
	st.LocalBusy = plugin.CleanText(filepath.Base(path), 60)
	if st.LocalBusy == "" {
		// A name of nothing but what cleaning takes out.
		st.LocalBusy = "所选的文件"
	}
	app.Toast = "正在检查 " + st.LocalBusy + "…"
	async(app, func() (*plugin.Offer, error) {
		// Not to wait long on a network that is down: the index read
		// before stands in.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		idx, stale, err := app.readIndex(ctx)
		cancel()
		app.dispatch(func() { app.setIndex(idx, stale, err) })
		return st.inst.PrepareLocal(idx, stale, path)
	}, func(o *plugin.Offer, err error) {
		st.LocalBusy = ""
		if err != nil {
			st.LocalErr = installErrText(err)
			app.Toast = "没装上：" + st.LocalErr
			return
		}
		if st.Offer != nil || st.Installing {
			return // another dialog came first
		}
		st.Offer, st.OfferOpen = o, true
	})
}

// preparing is what is being downloaded or checked, "" for nothing.
func (st *InstallState) preparing() string {
	if st.Preparing != "" {
		return st.Preparing
	}
	return st.LocalBusy
}

// Busy tells a plugin is being checked or installed: another cannot
// start meanwhile.
func (st *InstallState) Busy() bool { return st.preparing() != "" || st.Installing }

// installErrText is what the user is told of a failed install.
// Errors may hold what a plugin package says, file names included: they
// show cleaned and short, on one line, so that no page can make the app
// seem to say something.
func installErrText(err error) string {
	switch {
	case errors.Is(err, plugin.ErrIndexVersion):
		return "需要更新一集才能读插件列表"
	case errors.Is(err, context.DeadlineExceeded):
		return "下载超时，稍后再试"
	}
	return plugin.CleanText(err.Error(), maxErrText)
}

// maxErrText is how many characters of an error show.
const maxErrText = 120

// describe is an error with its cause, for the log.
func describe(err error) string {
	var ne *plugin.NetworkError
	if errors.As(err, &ne) {
		return ne.Err.Error()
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
	// The index may have changed while the dialog was open.
	if err := o.Refused(st.Index); err != nil {
		st.Offer, st.OfferOpen = nil, false
		app.Toast = err.Error()
		return
	}
	st.Installing = true
	loaded := app.Sources.installedSource(o.Manifest().ID) != nil
	async(app, func() (*plugin.Plugin, error) {
		return app.apply(o)
	}, func(p *plugin.Plugin, err error) {
		st.Installing = false
		st.Offer, st.OfferOpen = nil, false
		id := o.Manifest().ID
		if err != nil {
			log.Printf("plugins: install %s: %v", id, err)
			app.Toast = "安装失败：" + installErrText(err)
			if o.Installed != "" && !o.Reinstall {
				st.UpdateErr[id] = installErrText(err)
			}
			return
		}
		app.applied(o, p)
		if loaded {
			return
		}
		// A new source shows in the sidebar, unless the developer mode's
		// plugin of its id stands in for it; the source left keeps where
		// it was.
		if app.Sources.Get(id) == source.Source(p) {
			app.SetSourceOn(id, true)
			// Installed for the records of the versions before plugins,
			// from their page, it shows there, where the user goes on.
			if id == library.LegacySource && (app.Page == PageHistory || app.Page == PageFollows) {
				app.switchOnPage(p)
				return
			}
			app.Go(PageSources)
			app.switchOnPage(p)
		}
		// Its card shows, with its settings when it needs them (§13).
		app.ShowPlugin(id, p.NeedsSetup())
	})
}

// apply installs o and loads it: a plugin loaded already reloads in
// place, keeping its storage. A new plugin is made before anything is
// written; the install happens only while the version installed is the
// one o was offered against, so that an uninstall or another update
// meanwhile wins. It runs off the main thread.
func (app *App) apply(o *plugin.Offer) (*plugin.Plugin, error) {
	st := &app.Plugins
	id := o.Manifest().ID
	p, _ := app.Sources.installedSource(id).(*plugin.Plugin)
	fresh := p == nil
	if fresh {
		var err error
		if p, err = plugin.New(o.Package, app.pluginOptions()); err != nil {
			return nil, err
		}
	}
	if err := st.inst.Install(o); err != nil {
		return nil, err
	}
	if !fresh {
		if err := p.Reload(o.Package); err != nil {
			// The package compiled when it was checked; this cannot
			// happen but for want of memory. It loads at the next
			// launch.
			log.Printf("plugins: reload %s: %v", id, err)
		}
	}
	return p, nil
}

// applied takes a plugin installed or updated into the sources.
func (app *App) applied(o *plugin.Offer, p *plugin.Plugin) {
	st := &app.Plugins
	id := p.Info().ID
	if rec, ok := st.inst.Store.Get(id); !ok || rec.Version != o.Manifest().Version {
		return // uninstalled, or updated again, meanwhile
	}
	delete(st.Updates, id)
	delete(st.LoadErr, id)
	delete(st.UpdateErr, id)
	delete(st.Check, id)
	app.Sources.Add(p)
	switch {
	case o.Installed == "" || o.Reinstall:
		app.Toast = "已安装" + p.Info().Name
	case plugin.CompareVersions(o.Manifest().Version, o.Installed) < 0:
		// An older version from this computer.
		app.Toast = p.Info().Name + "已换成 " + p.Info().Version
	default:
		app.Toast = p.Info().Name + "已更新到 " + p.Info().Version
	}
	app.markBlocked()
	// The developer mode's plugin of the same id stays the one shown
	// and used (§13): nothing it shows reloads.
	if app.Sources.Get(id) != source.Source(p) {
		app.Toast += "；开发者模式正在用同一个片源"
		return
	}
	// What it showed loads again from the new code.
	if app.Src == source.Source(p) {
		app.refreshSource()
	} else {
		delete(app.kept, id)
	}
}

// ConfirmUpdate shows the update of the plugin id that reaches new
// hosts, for the user to agree to.
func (app *App) ConfirmUpdate(id string) {
	st := &app.Plugins
	if o := st.Updates[id]; o != nil && !st.Busy() && st.Offer == nil {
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
		app.Toast = "卸载失败：" + installErrText(err)
		return
	}
	s := app.Sources.installedSource(id)
	if p, ok := s.(*plugin.Plugin); ok {
		p.Close()
	}
	app.Sources.removeInstalled(id)
	delete(st.Updates, id)
	delete(st.Blocked, id)
	delete(st.LoadErr, id)
	delete(st.UpdateErr, id)
	delete(st.Check, id)
	if st.Marked == id {
		st.Marked = ""
	}
	// The developer mode's plugin of the same id keeps its data, which
	// it shares.
	if app.DataDir != "" && !(app.Dev.Plugin != nil && app.Dev.Plugin.Info().ID == id) {
		_ = os.RemoveAll(filepath.Join(app.DataDir, "plugins", "data", id))
	}
	if s != nil && app.Src == s {
		// A source of its id that is left, or another, where the user
		// left it.
		back := app.Sources.Get(id)
		if back == nil || !app.SourceOn(id) {
			back = app.firstOn()
		}
		app.switchOnPage(back)
	}
	delete(app.kept, id)
	if st.Offer != nil && st.Offer.Manifest().ID == id && !st.Installing {
		st.Offer, st.OfferOpen = nil, false
	}
	app.Toast = "已卸载" + name + "，观看记录还在"
}

// switchOnPage shows s where the user left it, staying on the app's page
// shown, as the sources page an uninstall happens on.
func (app *App) switchOnPage(s source.Source) {
	page := app.Page
	app.SwitchSource(s)
	if appPage(page) {
		for len(app.Stack) > 0 {
			app.CloseCollection()
		}
		app.Page, app.Lib.Page = page, page
	}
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
	// What one look at a plugin came to gives way to this one.
	for id, r := range st.Check {
		if r != CheckBusy {
			delete(st.Check, id)
		}
	}
	clear(st.UpdateErr)
	recs := app.InstalledList()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		idx, stale, err := app.readIndex(ctx)
		app.dispatch(func() { app.setIndex(idx, stale, err) })
		var found, failed int
		// What waited stays waiting when its plugin cannot be looked at
		// this time.
		was := st.inst.Store.Pending()
		pending := map[string]string{}
		if idx != nil {
			for _, rec := range recs {
				o, err := st.inst.CheckUpdate(ctx, idx, rec)
				switch {
				case errors.Is(err, plugin.ErrBlocked):
				case err != nil:
					// It is looked at again the next day, as the rest.
					failed++
					if v, ok := was[rec.ID]; ok {
						pending[rec.ID] = v
					}
					log.Printf("plugins: update %s: %s", rec.ID, describe(err))
				case o == nil:
				case len(o.Added) > 0:
					found++
					pending[rec.ID] = o.Manifest().Version
					app.dispatch(func() { st.Updates[rec.ID] = o })
				default:
					found++
					p, err := app.apply(o)
					app.dispatch(func() {
						if err != nil {
							log.Printf("plugins: update %s: %v", rec.ID, err)
							st.UpdateErr[rec.ID] = installErrText(err)
							return
						}
						app.applied(o, p)
						app.Toast = p.Info().Name + "已自动更新到 " + p.Info().Version
					})
				}
			}
			// What waits for the user is looked for again at the next
			// launch; the rest the next day.
			if !stale {
				_ = st.inst.Store.SetChecked(time.Now(), pending)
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
			case stale:
				app.Toast = "读不到最新的插件列表，稍后再试"
			case failed > 0:
				app.Toast = "有的片源检查更新失败，稍后再试"
			case found == 0:
				app.Toast = "片源都是最新的"
			}
		})
	}()
}

// CheckUpdate looks for an update of the installed plugin id now, as
// its card's menu asks: one that reaches no new host installs at once,
// another waits for the user. Its card tells how it went (§13).
func (app *App) CheckUpdate(id string) {
	st := &app.Plugins
	rec, ok := app.Installed(id)
	if st.inst == nil || !ok || rec.Local() || st.Checking || st.Check[id] == CheckBusy || st.Blocked[id] {
		return
	}
	st.Check[id] = CheckBusy
	delete(st.UpdateErr, id)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		idx, stale, indexErr := app.readIndex(ctx)
		app.dispatch(func() { app.setIndex(idx, stale, indexErr) })
		err := indexErr
		var o *plugin.Offer
		if idx != nil {
			o, err = st.inst.CheckUpdate(ctx, idx, rec)
		}
		// A plugin of the index, looked at in an index not read now, may
		// have a newer version the index read now would list.
		unsure := stale && idx != nil && idx.ByRepo(rec.Repo) != nil
		var p *plugin.Plugin
		var applyErr error
		if err == nil && o != nil && len(o.Added) == 0 {
			p, applyErr = app.apply(o)
		}
		app.dispatch(func() {
			delete(st.Check, id)
			switch {
			case errors.Is(err, plugin.ErrBlocked):
				// The card tells it was taken off the index.
			case err != nil:
				log.Printf("plugins: update %s: %s", id, describe(err))
				st.Check[id] = CheckFailed
			case o == nil && unsure:
				st.Check[id] = CheckFailed
			case o == nil:
				st.Check[id] = CheckLatest
			case len(o.Added) > 0:
				st.Updates[id] = o
				// It waits for the user, and is asked about again at the
				// next launch, as the daily look's.
				if !stale {
					pending := st.inst.Store.Pending()
					pending[id] = o.Manifest().Version
					_ = st.inst.Store.SetChecked(st.inst.Store.Checked(), pending)
				}
			case applyErr != nil:
				log.Printf("plugins: update %s: %v", id, applyErr)
				st.UpdateErr[id] = installErrText(applyErr)
			default:
				app.applied(o, p)
			}
		})
	}()
}

// watchUpdates looks for updates soon after launch and then every day;
// at launch also when updates wait for the user, to offer them again.
func (app *App) watchUpdates() {
	time.Sleep(20 * time.Second)
	app.dispatch(func() { app.checkUpdatesDue(true) })
	for {
		time.Sleep(time.Hour)
		app.dispatch(func() { app.checkUpdatesDue(false) })
	}
}

// checkUpdatesDue looks for updates when a day passed since the last
// look, or, at launch, when updates wait for the user.
func (app *App) checkUpdatesDue(launch bool) {
	store := app.Plugins.inst.Store
	if time.Since(store.Checked()) >= UpdateInterval || launch && len(store.Pending()) > 0 {
		app.CheckUpdates(false)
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
	// The dialog of a repository shows it, being checked (§14).
	if st := &app.Plugins; st.Offer == nil && st.Preparing == "" {
		st.Repo, st.RepoOpen = repo, true
	}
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
