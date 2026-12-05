package ui

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"time"

	core "github.com/giuem/ichiwa/internal/app"

	"github.com/egoist/mygo"

	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// tour walks the pages and saves a screenshot of each into the directory
// ICHIWA_TOUR names, then quits. It is for checking the interface.
func (app *App) tour() {
	dir := os.Getenv("ICHIWA_TOUR")
	if dir == "" {
		return
	}
	go func() {
		shot := func(name string, wait time.Duration) {
			time.Sleep(wait)
			png, err := app.win.CapturePage()
			if err != nil {
				fmt.Fprintln(os.Stderr, "capture:", err)
				return
			}
			_ = os.WriteFile(filepath.Join(dir, name+".png"), png, 0o644)
			fmt.Fprintln(os.Stderr, "shot", name)
		}
		goTo := func(page string) { app.win.Update(func() { app.Go(page) }) }
		// ICHIWA_TOUR_THEME=dark walks the pages in the dark appearance.
		if os.Getenv("ICHIWA_TOUR_THEME") == "dark" {
			mygo.RunOnMain(func() { mygo.Theme.SetSource(mygo.ThemeDark) })
		}
		// ICHIWA_TOUR_PART=sources walks only the sources page, and
		// ICHIWA_TOUR_PART=player only the player.
		switch os.Getenv("ICHIWA_TOUR_PART") {
		case "sources":
			app.tourSources(shot)
			endTour()
			return
		case "player":
			app.tourPlayer(shot)
			endTour()
			return
		}
		// Without a source the app shows the guide, and to a user of the
		// versions with Hongguo built in, the install of its plugin.
		var none bool
		mygo.RunOnMain(func() { none = app.Src == nil })
		if none {
			shot("01-guide", 8*time.Second)
			app.win.Update(func() { app.Plugins.OfferOpen = false; app.CancelOffer() })
			shot("02-guide-no-dialog", 2*time.Second)
			goTo(core.PageHistory)
			shot("03-history", 2*time.Second)
			app.win.Update(func() {
				if recs := app.Lib.Recent(); len(recs) > 0 {
					app.Open(recs[0].Source, recs[0].Card, -1)
				}
			})
			shot("04-record", 2*time.Second)
			app.win.Update(func() { app.Unavailable = nil; app.Go(core.PageSources) })
			shot("05-sources", 3*time.Second)
			endTour()
			return
		}
		// What the tour changes of the settings goes back as it was.
		var danmaku bool
		var off map[string]bool
		mygo.RunOnMain(func() { danmaku, off = app.Lib.Danmaku, maps.Clone(app.Lib.Off) })
		// The tour knows the pages of Hongguo's plugin, loaded with
		// ICHIWA_PLUGIN_DIR; of any other, those of the example plugin.
		hg := app.SourceID() == "hongguo"
		query, filterKey, filterValue, actors := "兔子", "genre", "奇幻", ""
		if hg {
			query, filterValue, actors = "总裁", "comic_series", "ranklist_celebrity"
		}
		shot("01-home", 8*time.Second)
		var nav []source.NavItem
		mygo.RunOnMain(func() { nav = app.Nav })
		// On a touch screen: the page scrolled, its bar frosted and its
		// title small.
		if touchOS && len(nav) > 0 {
			app.win.Update(func() { scrollOf(&app.Col(nav[0].ID).Results).Y = 600 })
			shot("01b-home-scrolled", 2*time.Second)
			app.win.Update(func() { scrollOf(&app.Col(nav[0].ID).Results).Y = 0 })
		}
		for i, it := range nav[min(1, len(nav)):] {
			goTo(it.ID)
			shot(fmt.Sprintf("%02d-nav-%d", i+2, i+2), 6*time.Second)
		}
		goTo(core.PageSearch)
		shot("10-search", 5*time.Second)
		app.win.Update(func() { app.Search.Query, app.Search.Focus = query[:3], true; app.Typed(query[:3]) })
		shot("11-suggest", 3*time.Second)
		app.win.Update(func() { app.Search.Query = query; app.submitSearch(query) })
		shot("12-results", 6*time.Second)
		app.win.Update(func() {
			if cs := app.Col(nav[0].ID); len(cs.Results.Items) > 0 {
				app.Lib.Danmaku = true
				app.Open(app.SourceID(), cs.Results.Items[0], -1)
			}
		})
		shot("13-player", 15*time.Second)
		app.win.Update(func() {
			if app.Watch != nil {
				app.Watch.TogglePlay()
			}
		})
		shot("14-player-paused", 2*time.Second)
		app.win.Update(func() { app.CloseWatch(); app.Go(core.PageHistory) })
		shot("15-history", 2*time.Second)
		goTo(core.PageFollows)
		shot("16-follows", 2*time.Second)
		goTo("filter")
		shot("17-filter", 6*time.Second)
		app.win.Update(func() { app.Col("filter").Choose(filterKey, filterValue) })
		shot("18-filter-chosen", 6*time.Second)
		goTo(nav[0].ID)
		shot("18-home-resume", 3*time.Second)
		if !hg {
			app.win.Update(func() { app.Col("filter").Choose(filterKey, "broken") })
			shot("19-filter-broken", 3*time.Second)
		}
		goTo("rank")
		if actors != "" {
			app.win.Update(func() { app.Col("rank").Choose("content", actors) })
		}
		shot("20-rank", 6*time.Second)
		app.win.Update(func() {
			for _, it := range app.Col("rank").Results.Items {
				if it.Kind == source.CardCollection {
					app.OpenCollection(it)
					return
				}
			}
			app.OpenCollection(Card{Kind: source.CardCollection, ID: "person:p1", Title: "大兔子"})
		})
		shot("21-person", 6*time.Second)
		if touchOS {
			app.win.Update(func() {
				if n := len(app.Stack); n > 0 {
					scrollOf(&app.Stack[n-1].Results).Y = 400
				}
			})
			shot("21b-person-scrolled", 2*time.Second)
		}
		if !hg {
			app.win.Update(func() {
				app.Open(app.SourceID(), Card{Kind: source.CardMedia, ID: "bipbop", Title: "测试信号"}, 0)
			})
			shot("22-player-hls", 12*time.Second)
			app.win.Update(func() { app.CloseWatch(); app.Go(core.PageSources); app.LogOf = app.SourceID() })
			shot("23-log", 2*time.Second)
		}
		app.win.Update(func() { app.CloseWatch(); app.Go(core.PageSources) })
		shot("30-sources", 2*time.Second)
		// On a phone a dialog is a sheet along the bottom.
		if touchOS {
			app.win.Update(func() { app.askUninstall(app.SourceID()) })
			shot("30s-sheet", 2*time.Second)
			app.win.Update(func() { app.uninstallAsk, app.uninstallOpen = "", false })
		}
		// A source that signs in: the sign-in window, then the account.
		var signs bool
		mygo.RunOnMain(func() { signs = core.CanSignIn(app.Src) })
		if signs {
			app.win.Update(func() { app.SignIn(app.SourceID()) })
			shot("30a-sign-in", time.Second)
			app.win.Update(func() { app.CancelSignIn() })
			shot("30b-sign-in-canceled", 2*time.Second)
		}
		app.win.Update(func() {
			for _, s := range app.SourcesOn() {
				if s != app.Src {
					app.SwitchSource(s)
					return
				}
			}
		})
		shot("31-switched", 8*time.Second)
		app.win.Update(func() {
			for _, s := range app.Sources.All() {
				app.SetSourceOn(s.Info().ID, false)
			}
			app.Go("")
		})
		shot("32-no-source", 2*time.Second)
		app.win.Update(func() {
			for _, s := range app.Sources.All() {
				app.SetSourceOn(s.Info().ID, !off[s.Info().ID])
			}
			app.Lib.Danmaku = danmaku
			app.Lib.MarkDirty()
		})
		endTour()
	}()
}

// tourSources walks the sources page: Installed with a plugin from the
// index installed and the developer mode's of ICHIWA_PLUGIN_DIR, its
// settings asked for, Discover, the dialogs, a narrow window, in the
// light and the dark appearance.
func (app *App) tourSources(shot func(string, time.Duration)) {
	do := func(fn func()) { app.win.Update(fn) }
	// A plugin of the index, installed as the user would.
	do(func() { app.Go(core.PageSources); app.SetTab(core.TabDiscover) })
	shot("s01-discover", 6*time.Second)
	do(func() {
		if es := app.SortedIndex(); len(es) > 0 {
			app.PrepareInstall(es[0].Repo)
		}
	})
	shot("s02-offer", 10*time.Second)
	do(app.ConfirmOffer)
	shot("s03-installed-marked", 6*time.Second)
	do(func() {
		if app.Dev.Plugin != nil {
			app.OpenSettings(app.Dev.Plugin.Info().ID)
		}
	})
	shot("s04-settings", 3*time.Second)
	do(func() { app.Plugins.RepoOpen, app.Plugins.Repo = true, "owner/repo" })
	shot("s05-repo-dialog", 2*time.Second)
	do(func() { app.Plugins.RepoOpen = false; app.src.devOpen = true })
	shot("s06-dev-dialog", 2*time.Second)
	do(func() { app.src.devOpen = false })
	// Each width, in the light and the dark appearance.
	for _, w := range []int{1280, 800, core.MinWindowWidth} {
		for _, theme := range []mygo.ThemeSource{mygo.ThemeLight, mygo.ThemeDark} {
			do(func() {
				app.win.SetSize(w, 820)
				mygo.Theme.SetSource(theme)
				app.SetTab(core.TabInstalled)
			})
			name := fmt.Sprintf("s2-%04d-%s", w, theme)
			shot(name+"-installed", 3*time.Second)
			do(func() { app.SetTab(core.TabDiscover) })
			shot(name+"-discover", 3*time.Second)
		}
	}
	do(func() {
		app.Plugins.Offer = tourOffer()
		app.Plugins.OfferOpen = true
	})
	shot("s30-narrow-offer", 2*time.Second)
	do(func() { app.Plugins.Offer, app.Plugins.OfferOpen = nil, false; mygo.Theme.SetSource(mygo.ThemeSystem) })
}

// tourPlayer walks the player: a drama held upright, playing and paused,
// its sheets, a swipe midway and the boost; then a wide drama, in its band
// and turned on its side. It looks for one of each among the dramas of the
// first page.
func (app *App) tourPlayer(shot func(string, time.Duration)) {
	do := func(fn func()) { app.win.Update(fn) }
	touch := func(fn func(w *Watching, t *touchState)) {
		do(func() {
			if app.Watch != nil {
				fn(app.Watch, touchOf(app.Watch))
			}
		})
	}
	shot("p00-home", 8*time.Second)
	var nav []source.NavItem
	mygo.RunOnMain(func() { nav = app.Nav })
	open := func(card Card) {
		do(func() { app.Lib.Danmaku = true; app.Open(app.SourceID(), card, -1) })
	}
	// size waits for the video of the drama opened, and is its size.
	size := func() (vw, vh int) {
		for range 40 {
			time.Sleep(500 * time.Millisecond)
			mygo.RunOnMain(func() {
				if w := app.Watch; w != nil && w.Player != nil && w.Player.Ready() {
					vw, vh = w.Player.Size()
				}
			})
			if vw > 0 {
				return vw, vh
			}
		}
		return 0, 0
	}
	var upright, wide *Card
	for _, page := range nav {
		if upright != nil && wide != nil {
			break
		}
		do(func() { app.CloseWatch(); app.Go(page.ID) })
		time.Sleep(6 * time.Second)
		var items []Card
		mygo.RunOnMain(func() { items = app.Col(page.ID).Results.Items })
		tried := 0
		for i := range items {
			if items[i].Kind != source.CardMedia || tried == 3 || upright != nil && wide != nil {
				continue
			}
			tried++
			open(items[i])
			vw, vh := size()
			switch {
			case vw == 0:
			case wideVideo(vw, vh) && wide == nil:
				wide = &items[i]
			case !wideVideo(vw, vh) && upright == nil:
				upright = &items[i]
			}
		}
	}
	fmt.Fprintln(os.Stderr, "tour: upright", upright != nil, "wide", wide != nil)
	if upright != nil {
		open(*upright)
		size()
		shot("p10-playing", 4*time.Second)
		touch(func(w *Watching, t *touchState) { t.chromeOn, t.chromeAt = true, time.Now() })
		shot("p11-chrome", time.Second)
		touch(func(w *Watching, _ *touchState) { w.TogglePlay() })
		shot("p12-paused", 2*time.Second)
		touch(func(w *Watching, t *touchState) { w.TogglePlay(); t.sheet = episodesSheet })
		shot("p13-episodes", 2*time.Second)
		touch(func(_ *Watching, t *touchState) { t.sheet = noSheet })
		time.Sleep(time.Second)
		touch(func(_ *Watching, t *touchState) { t.tall, t.sheet = true, episodesSheet })
		shot("p14-episodes-tall", 2*time.Second)
		touch(func(_ *Watching, t *touchState) { t.tall, t.sheet = false, speedSheet })
		shot("p15-speed", 2*time.Second)
		touch(func(w *Watching, t *touchState) { w.SetSpeed(1.5); t.sheet = moreSheet })
		shot("p16-more", 2*time.Second)
		touch(func(_ *Watching, t *touchState) { t.sheet = danmakuSheet })
		shot("p17-danmaku", 2*time.Second)
		touch(func(w *Watching, t *touchState) { t.sheet = noSheet; w.SetSpeed(1) })
		time.Sleep(time.Second)
		touch(func(w *Watching, t *touchState) {
			_, h := app.win.Size()
			t.peek = -0.4 * float32(h)
		})
		shot("p18-swipe", time.Second)
		touch(func(w *Watching, t *touchState) { t.peek = 0; w.HoldBoost(true) })
		shot("p19-boost", time.Second)
		touch(func(w *Watching, _ *touchState) { w.LockBoost(true); w.HoldBoost(false) })
		shot("p20-boost-locked", time.Second)
		touch(func(w *Watching, _ *touchState) { w.LockBoost(false) })
	}
	if wide != nil {
		open(*wide)
		size()
		shot("p30-wide", 4*time.Second)
		touch(func(_ *Watching, t *touchState) { t.turn(true, time.Now()) })
		shot("p31-wide-landscape", 3*time.Second)
		shot("p32-wide-landscape-bare", chromeLinger+time.Second)
		touch(func(w *Watching, _ *touchState) { w.Drawer = true })
		shot("p33-wide-landscape-episodes", 2*time.Second)
		touch(func(w *Watching, t *touchState) { w.Drawer, t.sheet = false, moreSheet })
		shot("p34-wide-landscape-more", 2*time.Second)
		touch(func(_ *Watching, t *touchState) { t.sheet = noSheet; t.turn(false, time.Now()) })
		shot("p35-wide-upright-again", 3*time.Second)
	}
	do(app.CloseWatch)
	shot("p40-closed", 2*time.Second)
}

// tourOffer is an update that asks for more, to show its dialog.
func tourOffer() *plugin.Offer {
	hosts := []string{"api.example.com", "img.example.com", "cdn.example.com", "*.video.example.com", "{setting:server}", "auth.example.com", "m.example.com", "static.example.com"}
	man := &plugin.Manifest{ID: "demo", Name: "示例片源", Version: "1.3.0", License: "MIT", Description: "一句话介绍这个插件。",
		Network: hosts, Settings: []plugin.Setting{{Key: "server", Label: "服务器", Type: plugin.SettingURL}}}
	return &plugin.Offer{Repo: "someone/ichiwa-demo", Listed: true, Package: &plugin.Package{Manifest: man}, Installed: "1.2.0", Added: []string{"auth.example.com", "{setting:server}"}}
}

// endTour quits the app at the end of a tour. Phones' apps never quit
// themselves, so there the process ends.
func endTour() {
	if touchOS {
		os.Exit(0)
	}
	mygo.RunOnMain(func() { mygo.App.Quit() })
}
