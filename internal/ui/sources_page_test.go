package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/plugin"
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

// A plugin's card says what it may reach and has its settings: a value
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

	// Turned off, the card has no settings.
	app.SetSourceOn("userserver", false)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTextField, "服务器地址"); ok {
		t.Error("a source off shows its settings")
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
			ui.Column(c).Width(sidebarWidth).Children(func() { app.sidebar(c) })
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
	os.WriteFile(filepath.Join(dir, "index.js"), []byte(`export function navigation() { return { items: [] }; }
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

// In a narrow window the controls of a card go under its name, not the
// name squeezed beside them; in a wide one, beside it.
func TestCardControlsWrap(t *testing.T) {
	app := viewApp(t, lightPalette(), settingsPlugin(t))
	app.Go(core.PageSources)
	for _, w := range []int{1200, sidebarWidth + 400} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Row(c).Fill().Children(func() {
				ui.Column(c).Width(sidebarWidth).Shrink(0)
				ui.Column(c).Grow(1).Children(func() { app.content(c) })
			})
		}, w, 900)
		tt.Frame()
		// The note under the name, in the column of what is said.
		note := accessOf(t, tt, ui.RoleAlert, plugin.SetupMessage).Bounds
		sw := accessOf(t, tt, ui.RoleSwitch, "打开自己的服务器").Bounds
		below := sw.Y >= note.Y+note.H
		if below != (w < 1000) {
			t.Errorf("at %d wide, the switch at %+v, the note at %+v", w, sw, note)
		}
		// The controls stay on one line.
		more := accessOf(t, tt, ui.RoleMenuButton, "自己的服务器的更多操作").Bounds
		if d := (more.Y + more.H/2) - (sw.Y + sw.H/2); d > sw.H/2 || d < -sw.H/2 {
			t.Errorf("at %d wide, the menu at %+v, the switch at %+v", w, more, sw)
		}
		if note.H > 2*note.W {
			t.Errorf("at %d wide, what is said is squeezed: %+v", w, note)
		}
	}
}
