// Package ui draws the app in MyGo's native UI: the window, its pages,
// the player, the menu bar and the media keys. It reads the state of
// internal/app and takes the user's actions to it.
package ui

import (
	_ "embed"
	"fmt"
	"log"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// The models of the protocol and of the app, as the views name them.
type (
	Card       = source.Card
	Media      = source.Media
	Season     = source.Season
	Section    = source.Section
	FilterRow  = source.FilterRow
	Record     = core.Record
	Feed       = core.Feed
	Watching   = core.Watching
	Collection = core.Collection
)

// App draws the app: the state is internal/app's, and it keeps only what
// is the window's own.
type App struct {
	*core.App
	win     *mygo.Window
	pal     palette
	posters *Posters
	// form is how this frame lays the app out, and insets how far the
	// system's bars reach in from the screen's edges, on a touch screen.
	form   form
	insets insets
	// tabClear is the room a page leaves at its bottom for the bar of
	// tabs, home the page of the source the home tab showed last, and
	// scrollTop what scrolls of the page shown, which choosing its tab
	// again scrolls to the top.
	tabClear  float32
	home      string
	scrollTop *ui.ScrollState

	// narrowed tells the window gave up the width of the folded panel.
	narrowed bool
	// quitting tells the window to really close, not just hide.
	quitting bool
	// hideOnLeave hides the window once it has left full screen.
	hideOnLeave bool
	// narrowedBy is the width it gave up.
	narrowedBy int
	// mini tells the window is the small window, and miniBack is the size
	// it goes back to.
	mini                 bool
	miniBackW, miniBackH int
	miniW, miniH         int
	miniFull             bool // the small window is in full screen
	miniFixUntil         time.Time
	// onTop is what the window was last told about staying on top.
	onTop bool

	// Told is the page title screen readers were last told of.
	Told string
	// historyFilter is the history page's filter, in historyFilters.
	historyFilter int
	shelf         ui.ScrollState
	follows       ui.ScrollState
	hotScroll     ui.ScrollState
	// pull is a page's pull to refresh.
	pull        ui.RefreshState
	cardGrid    cardGrid
	searchField ui.Handle
	// suggestsOpen is whether the search suggestions show: from the
	// field taking the focus to a press outside them or Escape. On a
	// touch screen searchFocus follows whether the field has the focus,
	// which the app takes away to let go of the keyboard.
	suggestsOpen bool
	searchFocus  bool
	// unavail is the record whose source is not available that the
	// dialog tells about, while unavailOpen.
	unavail     *core.Unavailable
	unavailOpen bool
	// menuFor is the source the menu bar was made for.
	menuFor source.Source

	// src is what the sources page keeps of its own.
	src sourcesState

	// uninstallAsk is the plugin the dialog asks to uninstall, while
	// uninstallOpen.
	uninstallAsk  string
	uninstallOpen bool
	// links are the ichiwa:// links that came before the app was ready.
	links []string

	// signIn is the sign-in window.
	signIn signInState

	// upd is a newer version found, which the sidebar marks, and its
	// dialog.
	upd updateState
}

// Post runs fn on the UI thread and redraws.
func (app *App) Post(fn func()) {
	if app.win != nil {
		app.win.Update(fn)
	}
}

// Sync runs fn on the UI thread and waits.
func (app *App) Sync(fn func()) { mygo.RunOnMain(fn) }

// Redraw redraws the window.
func (app *App) Redraw() {
	if app.win != nil {
		app.win.Invalidate()
	}
}

// videoPlayer is MyGo's player as the app's.
type videoPlayer struct{ *ui.VideoPlayer }

func (p videoPlayer) SetRate(r float64)   { p.VideoPlayer.SetRate(r) }
func (p videoPlayer) SetVolume(v float64) { p.VideoPlayer.SetVolume(v) }

// rawPlayer is the MyGo player under p, nil when there is none.
func rawPlayer(p core.Player) *ui.VideoPlayer {
	if v, ok := p.(videoPlayer); ok {
		return v.VideoPlayer
	}
	return nil
}

// OpenVideo opens a player for url, or the file path.
func (app *App) OpenVideo(url, path string) (core.Player, error) {
	playbackAudio()
	var p *ui.VideoPlayer
	var err error
	if url != "" {
		p, err = video.OpenURL(url)
	} else {
		p, err = video.Open(path)
	}
	if err != nil {
		return nil, err
	}
	return videoPlayer{p}, nil
}

// KeepAwake keeps the display on until release.
func (app *App) KeepAwake(reason string) func() { return mygo.Power.KeepAwake(reason, true) }

// SetAlwaysOnTop keeps the window above others, or not.
func (app *App) SetAlwaysOnTop(on bool) {
	if app.win != nil && on != app.onTop {
		app.onTop = on
		app.win.SetAlwaysOnTop(on)
	}
}

//go:embed assets/logo.png
var logoPNG []byte

var logo, _ = ui.DecodeBitmap(logoPNG)

func (app *App) view(c *ui.Context) {
	width, _ := c.Size()
	app.form = formFor(touchOS, width)
	app.insets, app.tabClear, app.scrollTop = insets{}, 0, nil
	if app.form.touch() {
		t, r, b, l := c.SafeArea()
		app.insets = insets{t, r, b, l}
	}
	if app.form == formTabs && app.insets.bottom <= keyboardAtLeast { // the keyboard hides the bar
		app.tabClear = tabBarClear(app.insets.bottom)
	}
	if app.win != nil { // none in tests
		app.syncMini()
		app.syncNarrow()
	}
	if app.win != nil && app.Src != app.menuFor { // the menu bar's search follows the source
		app.menuFor = app.Src
		app.setMenu()
	}
	if app.Watch == nil {
		app.SetAlwaysOnTop(false) // only the player page stays on top
	}
	if c.Theme().Dark || app.Watch != nil {
		app.pal = darkPalette()
	} else {
		app.pal = lightPalette()
	}
	if c.Preferences().HighContrast {
		app.pal = app.pal.contrasted()
	}
	applyPalette(c, app.pal)
	if app.Toast != "" {
		c.Toast(app.Toast)
		app.Toast = ""
	}

	app.updateDialog(c)
	app.unavailableDialog(c)
	app.repoDialog(c)
	app.devDialog(c)
	app.offerDialog(c)
	app.uninstallDialog(c)
	app.signInDialog(c)
	if app.Watch != nil {
		app.watchView(c)
		app.keepDrafts()
		return
	}
	if c.Vibrancy() {
		c.Root().Background(ui.Transparent)
	}
	if app.HasCap(source.CapSearch) {
		c.OnShortcut(ui.Cmd, ui.KeyF, func() { app.Go(core.PageSearch); app.Search.Focus = true })
	}
	if app.Page != "" && !core.AppPage(app.Page) && app.Page != core.PageSearch {
		app.home = app.Page
	}
	if app.form.touch() {
		// The system's bars show the page's background.
		c.Root().Background(app.pal.bg)
	}
	if app.form == formTabs {
		app.tabsView(c)
		app.keepDrafts()
		app.Lib.Flush()
		return
	}
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		in := app.insets
		// On a touch screen it runs under the system's bars at its top,
		// side and bottom.
		side := ui.Column(c).Width(app.m().sidebar + in.left).Shrink(0).Role(ui.RoleNavigation).Label("主导航")
		if in != (insets{}) {
			side.Margin(-in.top, 0, -in.bottom, -in.left)
		}
		if !c.Vibrancy() {
			side.Background(app.pal.sidebar)
		}
		side.Children(func() { app.sidebar(c) })
		ui.Column(c.Key("main")).Grow(1).Background(app.pal.bg).Role(ui.RoleRegion).Label("内容").Children(func() {
			app.content(c)
		})
	})
	app.keepDrafts()
	app.Lib.Flush()
}

func navIcon(ic source.Icon) *ui.SVG {
	switch ic {
	case source.IconHome:
		return iconHome
	case source.IconFilm:
		return iconFilm
	case source.IconSparkles:
		return iconSparkles
	case source.IconTrophy:
		return iconTrophy
	case source.IconFilter:
		return iconSliders
	case source.IconFire:
		return iconFlame
	default:
		return iconHome
	}
}

func (app *App) sidebar(c *ui.Context) {
	p := app.pal
	in := app.insets
	col := ui.Column(c).Fill().Gap(2)
	if app.form.touch() {
		col.Padding(in.top+12, 12, in.bottom+14, in.left+12)
	} else {
		col.Padding(max(c.TitleBar().Height, 28)+10, 12, 14).DragWindow()
	}
	col.Children(func() {
		app.sourceSwitch(c)
		if app.Src != nil {
			app.navSection(c, "发现")
		}
		for _, item := range app.Nav {
			app.navItem(c, navIcon(item.Icon), item.Title, item.ID, 0)
		}
		if app.HasCap(source.CapSearch) {
			app.navItem(c, iconSearch, "搜索", core.PageSearch, 0)
		}
		app.navSection(c, "我的")
		app.navItem(c, iconClock, "继续观看", core.PageHistory, len(app.Lib.History))
		app.navItem(c, iconHeart, "追剧", core.PageFollows, len(app.Lib.Follows))
		ui.Spacer(c)
		ui.Row(c).Padding(0, 8, 6).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Image(c, logo).Size(36, 36).Margin(-3, -3, -3, -3)
			ui.Text(c, "一集").FontSize(15).Bold().TextColor(p.text)
		})
		// Phones and tablets have no updater: their stores update the app,
		// and the sources page tells the version.
		if v := mygo.App.Version(); v != "" && !app.form.touch() {
			ui.Row(c).Padding(0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "v"+v).FontSize(10.5).TextColor(p.faint)
				if up := app.upd.up; up != nil {
					b := ui.ButtonBase(c.Key("new-version")).Height(18).PaddingX(7).Radius(999).Center().FocusRing(false).
						Label("新版本 " + up.Version).Description("点击查看并安装")
					pressable(b, p.accentSoft, p.accentSoft.Mix(p.accent, 0.1), 0.95)
					b.Children(func() { ui.Text(c, "新版本").FontSize(10.5).FontWeight(600).TextColor(p.accent).SingleLine() })
					if b.Clicked() {
						app.upd.Open = true
					}
				}
			})
		}
		if runtime.GOOS != "darwin" && !app.form.touch() { // a hidden title bar hides the menu bar
			b := ui.ButtonBase(c.Key("updates")).Padding(4, 10).Justify(ui.Start).FocusRing(false).Label("检查更新")
			b.Children(func() { ui.Text(c, "检查更新").FontSize(10.5).TextColor(ternary(b.Hovered(), p.muted, p.faint)) })
			if b.Clicked() {
				go app.checkForUpdates(true)
			}
		}
	})
}

func (app *App) navSection(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(10.5).FontWeight(700).LetterSpacing(1.5).TextColor(app.pal.faint).Padding(16, 10, 6).Role(ui.RoleHeading).Level(2)
}

func (app *App) navItem(c *ui.Context, icon *ui.SVG, label, page string, count int) {
	p := app.pal
	m := app.m()
	selected := app.Page == page && len(app.Stack) == 0
	b := ui.ButtonBase(c.Key(page)).Height(m.navRow).PaddingX(10).Gap(10).Radius(8).AlignItems(ui.Center).Justify(ui.Start).Label(label)
	if selected {
		b.Current(ui.CurrentPage)
	}
	if count > 0 {
		b.Description(fmt.Sprintf("%d部", count))
	}
	raised := ternary(p.dark, p.surface, p.elevated)
	bg := ui.Transparent
	switch {
	case selected:
		bg = raised
	case b.Hovered():
		bg = p.hover
	}
	b.Background(b.AnimateColor("bg", bg, quick))
	on := b.AnimateTo("on", boolf(selected), quick)
	if !p.dark {
		b.Shadow(0, 1, 3, 0, p.shade.Alpha(0.6*on))
	}
	color := p.muted
	if selected {
		color = p.accent
	}
	b.Children(func() {
		ui.Box(c).Absolute().Left(0).Top(m.navRow/2-8).Bottom(m.navRow/2-8).Width(3).Radius(2).Gradient(p.accent, p.accent2, 180).Opacity(on)
		ui.Icon(c, icon).Size(m.navIcon, m.navIcon).TextColor(b.AnimateColor("icon", color, quick))
		t := ui.Text(c, label).FontSize(m.navText).FontWeight(500).TextColor(p.text).Grow(1)
		if selected {
			t.FontWeight(700)
		}
		if count > 0 {
			ui.Text(c, itoa(count)).FontSize(10.5).FontWeight(600).TextColor(ternary(selected, p.accent, p.muted)).
				Padding(1, 7).Radius(999).Background(ternary(selected, p.accentSoft, p.text.Alpha(0.07)))
		}
	})
	if b.Clicked() {
		app.Go(page)
	}
}

func (app *App) content(c *ui.Context) {
	if app.InitErr != "" {
		app.centered(c, iconX, "启动失败", app.InitErr, nil)
		return
	}
	// A source whose required settings are not filled in shows none of
	// its pages, and is not called (§14).
	if app.Src != nil && app.NeedsSetup(app.Src) && !core.AppPage(app.Page) {
		if app.Page != core.PageSearch {
			app.homeTop(c)
		}
		app.setupNeeded(c, plugin.SetupMessage, "在片源管理里填好“"+app.Src.Info().Name+"”的设置。")
		return
	}
	if n := len(app.Stack); n > 0 {
		app.collectionPage(c, app.Stack[n-1], true)
		app.blockedBanner(c)
		return
	}
	switch app.Page {
	case core.PageSources:
		app.sourcesPage(c)
		return
	case core.PageSearch:
		app.searchPage(c)
		app.blockedBanner(c)
		return
	case core.PageHistory:
		app.historyPage(c)
		return
	case core.PageFollows:
		app.followsPage(c)
		return
	}
	switch {
	case app.Src == nil:
		app.guidePage(c)
	case app.Page != "":
		app.collectionPage(c, app.Col(app.Page), false)
		app.blockedBanner(c)
	default:
		app.navState(c)
	}
}

// navState is what shows of the source shown before its pages: while its
// navigation loads, and why it did not.
func (app *App) navState(c *ui.Context) {
	app.homeTop(c)
	switch {
	case app.NavErr != "" && app.NavCode == source.ErrSetup:
		app.setupNeeded(c, "片源的设置需要修改", app.NavErr)
	case app.NavErr != "" && app.NavCode == source.ErrSignIn && core.CanSignIn(app.Src):
		app.signInNeeded(c, app.Src, "需要先登录", app.NavErr)
	case app.NavErr != "":
		app.centered(c, iconX, "片源加载失败", app.NavErr, func() { app.NavErr = ""; app.LoadNav() })
	default:
		app.skeletonGrid(c, 3)
	}
}

// openLink shows the window and what an ichiwa:// link asks for.
func (app *App) openLink(u string) {
	if app.win != nil {
		app.win.Show()
		app.win.Focus()
	}
	app.OpenLink(u)
	app.Redraw()
}

// hideWindow takes the window off the screen and leaves the app running.
// A full screen window leaves full screen first, or its space stays behind
// empty.
func (app *App) hideWindow() {
	if app.win.IsFullScreen() {
		app.hideOnLeave = true
		app.win.SetFullScreen(false)
		return
	}
	app.widen()
	app.win.Hide()
}

// Run starts the app and returns when it quits.
func Run() {
	// Windows and Linux start the app again for a link: the instance
	// running takes it.
	if runtime.GOOS != "darwin" && !touchOS && !mygo.App.RequestSingleInstanceLock() {
		return
	}
	left := fixDirs()
	app := &App{}
	// Links of the website, ichiwa://install-plugin?repo=…, the one the
	// app was started with included.
	mygo.App.OnOpenURL(func(u string) {
		if app.App == nil {
			app.links = append(app.links, u)
			return
		}
		app.openLink(u)
	})
	mygo.App.OnSecondInstance(func([]string, string) {
		if app.win != nil {
			app.win.Show()
			app.win.Focus()
		}
	})
	mygo.App.WhenReady(func() {
		dataDir, _ := mygo.App.Path(mygo.PathUserData)
		cacheDir, _ := mygo.App.Path(mygo.PathCache)
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:                "一集",
			Width:                1280,
			Height:               820,
			MinWidth:             core.MinWindowWidth,
			MinHeight:            core.MinWindowHeight,
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: 18, Y: 18},
			Vibrancy:             mygo.VibrancySidebar,
			BackgroundColor:      "light-dark(#ffffff, #141416)",
			StateKey:             "main",
			Content: ui.View(func(c *ui.Context) {
				if app.App != nil {
					app.view(c)
				}
			}),
		})
		app.posters = newPosters(cacheDir, app.win.Invalidate)
		for _, d := range mygo.Screen.Displays() {
			app.posters.scale = max(app.posters.scale, d.ScaleFactor)
		}
		app.App = core.New(core.Config{
			DataDir:  dataDir,
			CacheDir: cacheDir,
			Version:  mygo.App.Version(),
			Locale:   userLocale(),
			Host:     app,
		})
		app.posters.route = app.Sources.ImageRoute
		app.SignInUI = core.SignInUI{OpenURL: openExternal, WebSignIn: app.webSignIn}
		app.setMenu()
		app.mediaKeys()
		app.win.OnClose(func(e *mygo.CloseEvent) {
			// Only macOS has a Dock icon to bring the window back.
			if !app.quitting && runtime.GOOS == "darwin" {
				e.PreventDefault()
				app.CloseWatch()
				app.Lib.Flush()
				app.hideWindow()
				return
			}
			if app.Watch != nil {
				app.Watch.Close()
			}
			app.widen()
			app.Lib.Flush()
		})
		app.win.OnLeaveFullScreen(func() {
			if app.hideOnLeave {
				app.hideOnLeave = false
				app.hideWindow()
			}
		})
		// The Dock icon brings back the window closing hid.
		mygo.App.OnActivate(func(visible bool) {
			if !visible && !app.win.IsMinimized() {
				app.win.Show()
			}
		})
		// A phone's app going to the background, or its screen locking.
		if touchOS {
			mygo.Power.OnSuspend(func() {
				app.Sync(func() {
					if app.Watch != nil {
						app.Watch.Backgrounded()
					}
				})
			})
		}
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { app.quitting = true })
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { app.widen(); app.Lib.Close(); app.SaveFeeds(true) })
		// Saves progress now and then, in case the app is killed.
		go func() {
			for range time.Tick(10 * time.Second) {
				mygo.RunOnMain(func() { app.Flush(false) })
			}
		}()
		go app.watchUpdates()
		app.Launch(app.links)
		app.links = nil
		app.Redraw()
		app.tour()
		if left != "" {
			go tellLeft(app.win, dataDir, left)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
