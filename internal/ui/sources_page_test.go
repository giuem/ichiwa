package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
	"github.com/giuem/ichiwa/internal/source/sourcetest"
)

func init() {
	// The tests reach no network for the pictures of the owners.
	ownerAvatar = func(string) string { return "" }
}

// settingsPlugin is the plugin of the tests with settings: a required
// server, a password, a switch and a choice.
func settingsPlugin(t *testing.T) *plugin.Plugin {
	t.Helper()
	p, err := plugin.Open(filepath.Join("..", "plugin", "testdata", "userserver"), plugin.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fieldOf is the text field named name, clicked to focus it.
func focusField(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	r := accessOf(t, tt, ui.RoleTextField, name).Bounds
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
}

// openSheet opens the settings of the plugin name from its card.
func openSheet(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name + "的设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
}

// A plugin's card says what it may reach and opens its settings: a value
// not fit is not kept and its field says why, one fit is kept as Enter is
// pressed; a password is hidden until shown; a switch and a choice are
// kept as they change.
func TestPluginCardSettings(t *testing.T) {
	p := settingsPlugin(t)
	app := viewApp(t, lightPalette(), p)
	app.Go(core.PageSources)
	tt := ui.NewTester(app.content, 1100, 900)
	tt.Frame()
	accessOf(t, tt, ui.RoleGroup, "自己的服务器")
	accessOf(t, tt, ui.RoleAlert, plugin.SetupMessage)
	if !tt.HasText("可以访问 api.example.test、*.cdn.example.test，还会访问你在设置里填的服务器") {
		t.Errorf("the permissions: %q", tt.Texts())
	}

	openSheet(t, tt, "自己的服务器")
	focusField(t, tt, "服务器地址")
	tt.Type("nas.local")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if p.Setting("server") != "" {
		t.Fatal("a bad url was kept")
	}
	if a := accessOf(t, tt, ui.RoleTextField, "服务器地址"); !a.Invalid || a.Value != "nas.local" {
		t.Errorf("the field of a bad url: %+v", a)
	}
	for range len("nas.local") {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("http://nas.local:8096/")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if p.Setting("server") != "http://nas.local:8096" {
		t.Fatalf("kept %q", p.Setting("server"))
	}
	tt.Frame()
	if a := accessOf(t, tt, ui.RoleTextField, "服务器地址"); a.Invalid || a.Value != "http://nas.local:8096" {
		t.Errorf("the field of a url kept: %+v", a)
	}
	if tt.HasText(plugin.SetupMessage) {
		t.Error("set up, the card still asks for it")
	}

	if a := accessOf(t, tt, ui.RoleTextField, "API 密钥"); !a.Password {
		t.Error("a password shows")
	}
	if err := tt.Click("显示API 密钥"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a := accessOf(t, tt, ui.RoleTextField, "API 密钥"); a.Password {
		t.Error("a password shown stays hidden")
	}
	// It is kept as the focus leaves it.
	focusField(t, tt, "API 密钥")
	tt.Type("k1")
	focusField(t, tt, "服务器地址")
	if p.Setting("key") != "k1" {
		t.Errorf("the password left: %q", p.Setting("key"))
	}

	sw := accessOf(t, tt, ui.RoleSwitch, "高清").Bounds
	tt.ClickAt(sw.X+sw.W/2, sw.Y+sw.H/2)
	tt.Frame()
	if p.Setting("hd") != "true" {
		t.Errorf("the switch: %q", p.Setting("hd"))
	}
	if a := accessOf(t, tt, ui.RoleSwitch, "高清"); !a.Checked {
		t.Error("the switch kept is off")
	}

	// A choice with an option of no value offers no "nothing chosen".
	if a := accessOf(t, tt, ui.RolePopUpButton, "清晰度"); a.Value != "自动" {
		t.Errorf("the choice: %+v", a)
	}
	if !tt.HasText("自动") || tt.HasText("未选择") {
		t.Errorf("the choice shows: %q", tt.Texts())
	}

	// What is typed is kept as the page is left without the focus
	// leaving the field, as ⌘F leaves it.
	full := ui.NewTester(app.view, 1100, 900)
	full.Frame()
	full.Frame()
	focusField(t, full, "API 密钥")
	full.Type("2")
	app.Go(core.PageSearch)
	full.Frame()
	if p.Setting("key") != "k12" {
		t.Errorf("left with ⌘F: %q", p.Setting("key"))
	}
	if len(app.src.shown) != 0 {
		t.Error("the page left, a password stays shown")
	}
	app.Go(core.PageSources)

	// The page left, the sheet closed; turned off, the card has no way
	// to its settings.
	if app.src.settingsOpen {
		t.Error("the page left, the settings stay open")
	}
	tt.Frame()
	openSheet(t, tt, "自己的服务器")
	app.SetSourceOn("userserver", false)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTextField, "服务器地址"); ok {
		t.Error("a source off shows its settings")
	}
	if _, ok := tt.Access("自己的服务器的设置"); ok {
		t.Error("a source off offers its settings")
	}
}

// The settings asked for, as from the page of a source not set up: its
// card is marked, and the first required setting not filled in takes
// the focus.
func TestOpenSettingsFocuses(t *testing.T) {
	p := settingsPlugin(t)
	app := viewApp(t, lightPalette(), p)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Column(c).Width(metricsOf[formDesktop].sidebar).Children(func() { app.sidebar(c) })
			ui.Column(c).Grow(1).Children(func() { app.content(c) })
		})
	}, 1200, 800)
	app.Go("")
	tt.Frame()
	// The sidebar marks it.
	accessOf(t, tt, ui.RoleMenuButton, "片源：自己的服务器，"+plugin.SetupMessage)
	if err := tt.Click("打开设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if app.Page != core.PageSources || app.Plugins.Marked != "userserver" {
		t.Fatalf("page %q, marked %q", app.Page, app.Plugins.Marked)
	}
	if a := accessOf(t, tt, ui.RoleTextField, "服务器地址"); !a.Focused {
		t.Error("the setting to fill in has no focus")
	}
	// Discover and back: the mark is gone.
	app.SetTab(core.TabDiscover)
	app.SetTab(core.TabInstalled)
	if app.Plugins.Marked != "" {
		t.Error("the mark stays through the tabs")
	}
}

// writePlugin writes a plugin folder of the manifest man.
func writePlugin(t *testing.T, man string) string {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(man), 0o644)
	os.WriteFile(filepath.Join(dir, "index.js"), []byte(`export function navigation() { return { items: [{ id: "a", title: "甲页" }, { id: "b", title: "乙页" }] }; }
export function collection() { return { items: [] }; }
export function media() { return {}; }
export function play() { return {}; }
`), 0o644)
	return dir
}

// Of many hosts, 3 are listed until the line is clicked; of any host,
// that it reaches any website.
func TestPermissionLine(t *testing.T) {
	many, err := plugin.Open(writePlugin(t, `{"id":"many","name":"多站","kind":"source","version":"1.0.0","apiVersion":1,"main":"index.js",
"permissions":{"network":["a.test","b.test","c.test","d.test","e.test"]}}`), plugin.Options{})
	if err != nil {
		t.Fatal(err)
	}
	any, err := plugin.Open(writePlugin(t, `{"id":"any","name":"全站","kind":"source","version":"1.0.0","apiVersion":1,"main":"index.js",
"permissions":{"network":["*"]}}`), plugin.Options{})
	if err != nil {
		t.Fatal(err)
	}
	app := viewApp(t, darkPalette(), many, any)
	app.Go(core.PageSources)
	tt := ui.NewTester(app.content, 1000, 900)
	tt.Frame()
	short := "可以访问 a.test、b.test、c.test 等 5 个网站"
	if a := accessOf(t, tt, ui.RoleButton, short); a.Expanded {
		t.Error("the hosts are said to be all listed")
	}
	if !tt.HasText("可以访问任何网站") {
		t.Error("any website is not told")
	}
	if err := tt.Click(short); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("可以访问 a.test、b.test、c.test、d.test、e.test") {
		t.Errorf("clicked, the hosts are not all listed: %q", tt.Texts())
	}
}

// A card turned off fades but for its controls; the developer mode's
// shows first, says so, and its menu reloads and closes it.
func TestCardsOrderAndFade(t *testing.T) {
	a := namedSource("a", "甲片源")
	app := viewApp(t, lightPalette(), a)
	if err := app.LoadDev(writePlugin(t, `{"id":"dev","name":"开发片源","kind":"source","version":"0.1.0","apiVersion":1,"main":"index.js"}`)); err != nil {
		t.Fatal(err)
	}
	defer app.UnloadDev()
	app.Go(core.PageSources)
	tt := ui.NewTester(app.content, 1000, 900)
	tt.Frame()
	dev, ok1 := tt.Find("开发片源")
	first, ok2 := tt.Find("甲片源")
	if !ok1 || !ok2 || dev.Y > first.Y {
		t.Fatalf("the developer mode's card is not first: %v %v", dev, first)
	}
	if !tt.HasText("开发者模式") || !tt.HasText("不访问网络") {
		t.Errorf("the developer mode's card: %q", tt.Texts())
	}
	if err := tt.Click("开发片源的更多操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := strings.Join(tt.Menu(), "|"); !strings.Contains(got, "日志") || !strings.Contains(got, "重新加载") || !strings.Contains(got, "关闭开发者模式") {
		t.Fatalf("menu = %q", got)
	}
	if err := tt.ChooseMenuItem("关闭开发者模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.Dev.Dir != "" || tt.HasText("开发片源") {
		t.Error("the developer mode stays")
	}
}

// A plugin that did not load has a card: why, and its menu installs it
// again or uninstalls it.
func TestBrokenCard(t *testing.T) {
	app := viewApp(t, lightPalette())
	rec := plugin.Installed{ID: "gone", Repo: "a/gone", Version: "1.0.0"}
	app.Plugins.LoadErr = map[string]string{"gone": "插件包坏了"}
	tt := ui.NewTester(func(c *ui.Context) { app.brokenCard(c, rec) }, 900, 400)
	tt.Frame()
	accessOf(t, tt, ui.RoleGroup, "gone")
	accessOf(t, tt, ui.RoleAlert, "加载失败")
	if !tt.HasText("插件包坏了") || !tt.HasText("来自 a/gone") {
		t.Errorf("the card: %q", tt.Texts())
	}
	if err := tt.Click("gone的更多操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := strings.Join(tt.Menu(), "|"); !strings.Contains(got, "重新安装") || !strings.Contains(got, "卸载…") {
		t.Fatalf("menu = %q", got)
	}
}

// The cards of the plugins stand side by side in a wide window, one
// under the other in a narrow one, each with its switch and menu at its
// top, by its icon.
func TestCardsInAGrid(t *testing.T) {
	app := viewApp(t, lightPalette(), settingsPlugin(t), namedSource("a", "甲片源"))
	app.Go(core.PageSources)
	for _, w := range []int{1200, int(metricsOf[formDesktop].sidebar) + 400} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Row(c).Fill().Children(func() {
				ui.Column(c).Width(metricsOf[formDesktop].sidebar).Shrink(0)
				ui.Column(c).Grow(1).Children(func() { app.content(c) })
			})
		}, w, 900)
		tt.Frame()
		one := accessOf(t, tt, ui.RoleGroup, "自己的服务器").Bounds
		two := accessOf(t, tt, ui.RoleGroup, "甲片源").Bounds
		if side := two.X > one.X+one.W; side != (w >= 1000) {
			t.Errorf("at %d wide, the cards at %+v and %+v", w, one, two)
		}
		sw := accessOf(t, tt, ui.RoleSwitch, "打开自己的服务器").Bounds
		note := accessOf(t, tt, ui.RoleAlert, plugin.SetupMessage).Bounds
		if sw.Y > note.Y || sw.X+sw.W > one.X+one.W {
			t.Errorf("at %d wide, the switch at %+v, the note at %+v, the card at %+v", w, sw, note, one)
		}
	}
}

// The controls of a card, its buttons with words among them, stay inside
// it at every width: beside what is said, or wrapped under it.
func TestCardControlsStayInside(t *testing.T) {
	q := make(chan func(), 64)
	account := func(id, name string, acct *source.Account) *sourcetest.Source {
		return &sourcetest.Source{
			InfoData:    source.Info{ID: id, Name: name, Version: "1.0.0", Capabilities: []source.Capability{source.CapAccount}},
			AccountData: acct,
		}
	}
	in := account("in", "已登录的片源", &source.Account{ID: "u", Name: strings.Repeat("很长的账号名", 6)})
	out := account("out", "没登录的片源", nil)
	app := &App{App: core.Headless(testLibrary(t), func(fn func()) { q <- fn }, in, out), pal: lightPalette(), posters: newPosters(t.TempDir(), func() {})}
	app.Go(core.PageSources)
	for _, w := range []int{core.MinWindowWidth, 800, 1280} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Row(c).Fill().Children(func() {
				ui.Column(c).Width(metricsOf[formDesktop].sidebar).Shrink(0)
				ui.Column(c).Grow(1).Children(func() { app.content(c) })
			})
		}, w, 1200)
		tt.Frame()
		for !app.AccountKnown(in) || !app.AccountKnown(out) {
			select {
			case fn := <-q:
				fn()
			case <-time.After(5 * time.Second):
				t.Fatal("no account")
			}
		}
		tt.Frame()
		tt.Frame()
		for _, c := range []struct{ card, button, sw string }{
			{"已登录的片源", "退出已登录的片源的登录", "打开已登录的片源"},
			{"没登录的片源", "登录没登录的片源", "打开没登录的片源"},
		} {
			card := accessOf(t, tt, ui.RoleGroup, c.card).Bounds
			for _, name := range []string{c.button, c.sw, c.card + "的更多操作"} {
				var b ui.Rect
				if a, ok := tt.Access(name); ok {
					b = a.Bounds
				} else {
					t.Fatalf("at %d wide: no %q", w, name)
				}
				if b.X+b.W > card.X+card.W || b.X < card.X || b.W <= 0 {
					t.Errorf("at %d wide, %q at %+v leaves its card at %+v", w, name, b, card)
				}
			}
		}
	}
}

// A setting typed in and left for the search from the menu bar is kept, and the
// source shown loads again: the search stays, with the focus in its field.
func TestDraftKeptForTheSearch(t *testing.T) {
	q := make(chan func(), 64)
	p := settingsPlugin(t)
	if _, err := p.SetSetting("server", "http://nas.local:8096"); err != nil {
		t.Fatal(err)
	}
	app := &App{App: core.Headless(testLibrary(t), func(fn func()) { q <- fn }, p), pal: lightPalette(), posters: newPosters(t.TempDir(), func() {})}
	drain := func() {
		for {
			select {
			case fn := <-q:
				fn()
			case <-time.After(300 * time.Millisecond):
				return
			}
		}
	}
	app.LoadNav()
	drain()
	app.Go(core.PageSources)
	tt := ui.NewTester(app.view, 1200, 900)
	tt.Frame()
	openSheet(t, tt, "自己的服务器")
	focusField(t, tt, "API 密钥")
	tt.Type("k")
	// The sheet holds ⌘F of the window; the menu bar's search, as it does.
	app.Go(core.PageSearch)
	app.Search.Focus = true
	tt.Frame()
	if p.Setting("key") != "k" {
		t.Fatalf("not kept: %q", p.Setting("key"))
	}
	drain()
	tt.Frame()
	tt.Frame()
	if app.Page != core.PageSearch {
		t.Fatalf("page = %q", app.Page)
	}
	if a := accessOf(t, tt, ui.RoleTextField, "搜索"); !a.Focused {
		t.Error("the search field has no focus")
	}
}

// From the settings of a source, a page of the sidebar clicked with a
// setting being typed in shows, though the source loads again.
func TestDraftKeptForAPage(t *testing.T) {
	q := make(chan func(), 64)
	p, err := plugin.Open(writePlugin(t, `{"id":"two","name":"两页","kind":"source","version":"1.0.0","apiVersion":1,"main":"index.js",
"settings":[{"key":"k","label":"密钥","type":"text"}]}`), plugin.Options{})
	if err != nil {
		t.Fatal(err)
	}
	app := &App{App: core.Headless(testLibrary(t), func(fn func()) { q <- fn }, p), pal: lightPalette(), posters: newPosters(t.TempDir(), func() {})}
	app.Go(core.PageSources)
	app.Nav = []source.NavItem{{ID: "a", Title: "甲页"}, {ID: "b", Title: "乙页"}}
	tt := ui.NewTester(app.view, 1200, 900)
	tt.Frame()
	openSheet(t, tt, "两页")
	focusField(t, tt, "密钥")
	tt.Type("v")
	app.Go("b") // as the sidebar's 乙页 does
	tt.Frame()
	if p.Setting("k") != "v" {
		t.Fatalf("not kept: %q", p.Setting("k"))
	}
	for {
		select {
		case fn := <-q:
			fn()
			continue
		case <-time.After(300 * time.Millisecond):
		}
		break
	}
	if app.Page != "b" {
		t.Errorf("page = %q", app.Page)
	}
}

// The settings asked for with all of them filled in, no setting takes
// the focus then, nor later as one is emptied.
func TestOpenSettingsFocusesOnce(t *testing.T) {
	p := settingsPlugin(t)
	if _, err := p.SetSetting("server", "http://nas.local:8096"); err != nil {
		t.Fatal(err)
	}
	app := viewApp(t, lightPalette(), p)
	app.OpenSettings("userserver")
	tt := ui.NewTester(app.content, 1100, 900)
	tt.Frame()
	if app.Plugins.FocusSetup {
		t.Fatal("still asked to focus a setting")
	}
	focusField(t, tt, "服务器地址")
	for range len("http://nas.local:8096") {
		tt.Key(0, ui.KeyBackspace)
	}
	focusField(t, tt, "API 密钥")
	tt.Frame()
	if a := accessOf(t, tt, ui.RoleTextField, "API 密钥"); !a.Focused {
		t.Error("the focus went back to the setting emptied")
	}
}

// A value not fit, left with the page, is told; the passwords shown
// hide again on Discover; the developer mode's folder shows its name
// whole in a narrow window.
func TestSettingsLeftAndDevFolder(t *testing.T) {
	p := settingsPlugin(t)
	app := viewApp(t, lightPalette(), p)
	app.Go(core.PageSources)
	tt := ui.NewTester(app.view, 1100, 900)
	tt.Frame()
	openSheet(t, tt, "自己的服务器")
	focusField(t, tt, "服务器地址")
	tt.Type("nas.local")
	app.Go(core.PageHistory)
	tt.Frame()
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "服务器地址没有保存：") {
		t.Errorf("not told: %q", tt.Texts())
	}
	app.Go(core.PageSources)
	tt.Frame()
	openSheet(t, tt, "自己的服务器")
	if err := tt.Click("显示API 密钥"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	app.SetTab(core.TabDiscover)
	tt.Frame()
	app.SetTab(core.TabInstalled)
	tt.Frame()
	openSheet(t, tt, "自己的服务器")
	if a := accessOf(t, tt, ui.RoleTextField, "API 密钥"); !a.Password {
		t.Error("a password shown stays shown through Discover")
	}

	dir := filepath.Join(t.TempDir(), strings.Repeat("很深的目录", 8), "我的插件文件夹")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"mine","name":"我的","kind":"source","version":"0.1.0","apiVersion":1,"main":"index.js"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "index.js"), []byte(`export function navigation() { return { items: [] }; }
export function collection() { return { items: [] }; }
export function media() { return {}; }
export function play() { return {}; }
`), 0o644)
	if err := app.LoadDev(dir); err != nil {
		t.Fatal(err)
	}
	defer app.UnloadDev()
	narrow := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Column(c).Width(metricsOf[formDesktop].sidebar).Shrink(0)
			ui.Column(c).Grow(1).Children(func() { app.content(c) })
		})
	}, core.MinWindowWidth, 900)
	narrow.Frame()
	if !narrow.HasText("我的插件文件夹") {
		t.Errorf("the folder's name is cut: %q", narrow.Texts())
	}
}
