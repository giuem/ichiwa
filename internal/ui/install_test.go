package ui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	core "github.com/giuem/ichiwa/internal/app"
	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

func testIndex() *plugin.Index {
	return &plugin.Index{Version: 1, Plugins: []plugin.IndexEntry{
		{ID: "future", Name: "未来片源", Kind: "music", Repo: "a/future", Version: "1.0.0", APIVersion: 2},
		{ID: "demo", Name: "示例片源", Description: "一句话介绍。", Kind: "source", Repo: "a/demo", Version: "1.2.0", APIVersion: 1},
	}}
}

// With nothing installed the sources page shows Discover: the plugins of
// the index, those this version cannot run without a way to install
// them, filtered as a search is typed.
func TestSourcesPageLists(t *testing.T) {
	app := viewApp(t, lightPalette())
	app.Plugins.Index = testIndex()
	app.Go("sources")
	tt := ui.NewTester(app.content, 1000, 900)
	tt.Frame()
	if app.Plugins.Tab != core.TabDiscover {
		t.Fatal("nothing installed, and Installed shows")
	}
	accessOf(t, tt, ui.RoleList, "插件列表")
	accessOf(t, tt, ui.RoleButton, "安装示例片源")
	if _, ok := tt.AccessByRole(ui.RoleButton, "安装未来片源"); ok {
		t.Error("a plugin this version cannot run has an install button")
	}
	if !tt.HasText("需要更新一集") || !tt.HasText("a") || !tt.HasText("一句话介绍。") {
		t.Errorf("a card does not say what it is: %q", tt.Texts())
	}
	// The search filters as it is typed, by name, description or
	// repository.
	app.src.query = "介绍"
	tt.Frame()
	if !tt.HasText("示例片源") || tt.HasText("未来片源") {
		t.Errorf("filtered by description: %q", tt.Texts())
	}
	app.src.query = "A/FUTURE"
	tt.Frame()
	if tt.HasText("示例片源") || !tt.HasText("未来片源") {
		t.Errorf("filtered by repository: %q", tt.Texts())
	}
	app.src.query = "没有的"
	tt.Frame()
	if !tt.HasText("没有找到“没有的”") {
		t.Error("an empty search does not say so")
	}
	app.src.query = ""
	// An index that could not be read now is said to be old.
	app.Plugins.IndexStale, app.Plugins.IndexErr = true, "网络错误"
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "插件列表不是最新的") {
		t.Error("an old index is not told")
	}
	accessOf(t, tt, ui.RoleButton, "重试")
	// No index at all: a way to try again.
	app.Plugins.Index = nil
	tt.Frame()
	accessOf(t, tt, ui.RoleButton, "重试")
	// A list of installed plugins that cannot be read is told.
	app.SetTab(core.TabInstalled)
	app.Plugins.StoreErr = "装好的片源列表读不出来"
	tt.Frame()
	accessOf(t, tt, ui.RoleAlert, "装好的片源列表读不出来")
}

// The guide lists plugins to install while there is no source.
func TestGuideListsPlugins(t *testing.T) {
	app := viewApp(t, lightPalette())
	app.Plugins.Index = testIndex()
	tt := ui.NewTester(app.content, 1000, 800)
	tt.Frame()
	accessOf(t, tt, ui.RoleHeading, "还没有片源")
	accessOf(t, tt, ui.RoleButton, "安装示例片源")
}

// A user with records of the versions that had Hongguo built in is led
// to install its plugin; without the index too, which can be read again.
func TestGuideAsksForHongguo(t *testing.T) {
	app := viewApp(t, lightPalette())
	app.Lib.Progress("hongguo", source.Card{Kind: source.CardMedia, ID: "m", Title: "剧"}, "", 1, 10, 5, 60)
	tt := ui.NewTester(app.content, 1000, 800)
	tt.Frame()
	accessOf(t, tt, ui.RoleHeading, "装上红果短剧，接着看")
	accessOf(t, tt, ui.RoleButton, "安装红果短剧")
	accessOf(t, tt, ui.RoleButton, "重试")
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "暂时读不到插件列表") {
		t.Error("the index missing is not told")
	}
	// Opening a record leads to the same install.
	app.Open("hongguo", source.Card{Kind: source.CardMedia, ID: "m", Title: "剧"}, -1)
	tv := ui.NewTester(app.view, 1000, 800)
	tv.Frame()
	tv.Frame()
	accessOf(t, tv, ui.RoleButton, "安装红果短剧")
}

// Hongguo taken off the index: the guide says so, and offers no install.
func TestGuideHongguoBlocked(t *testing.T) {
	app := viewApp(t, lightPalette())
	app.Lib.Progress("hongguo", source.Card{Kind: source.CardMedia, ID: "m", Title: "剧"}, "", 1, 10, 5, 60)
	app.Plugins.Index = &plugin.Index{Version: 1}
	app.Plugins.Index.Blocked.IDs = []string{"hongguo"}
	tt := ui.NewTester(app.content, 1000, 800)
	tt.Frame()
	accessOf(t, tt, ui.RoleHeading, "红果短剧暂时不能安装")
	if _, ok := tt.AccessByRole(ui.RoleButton, "安装红果短剧"); ok {
		t.Error("a blocked plugin is offered")
	}
}

// A record of a plugin that did not load leads to the sources page.
func TestRecordOfBrokenPluginDialog(t *testing.T) {
	app := viewApp(t, lightPalette())
	app.Unavailable = &core.Unavailable{Source: "hongguo", Name: "红果短剧", Title: "剧", Broken: true}
	tt := ui.NewTester(app.view, 1000, 800)
	tt.Frame()
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "没有加载成功") {
		t.Error("the dialog does not say the plugin did not load")
	}
	accessOf(t, tt, ui.RoleButton, "管理片源")
}

// The dialog tells what a plugin is, where it comes from, the hosts it
// reaches, those an update adds, and what it may do; cancelling installs
// nothing.
func TestOfferDialog(t *testing.T) {
	app := viewApp(t, darkPalette())
	man := &plugin.Manifest{ID: "demo", Name: "示例片源", Version: "1.3.0", License: "MIT", Network: []string{"api.example.com", "cdn.example.com"}}
	app.Plugins.Offer = &plugin.Offer{Repo: "a/demo", Package: &plugin.Package{Manifest: man}, Installed: "1.2.0", Added: []string{"cdn.example.com"}}
	app.Plugins.OfferOpen = true
	tt := ui.NewTester(app.view, 1000, 800)
	tt.Frame()
	accessOf(t, tt, ui.RoleHeading, "更新 示例片源 到 1.3.0？")
	text := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"github.com/a/demo", "1.2.0 → 1.3.0", "MIT", "api.example.com", "新增", "不在插件列表里", plugin.RiskNote} {
		if !strings.Contains(text, want) {
			t.Errorf("the dialog does not say %q", want)
		}
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.Plugins.Offer != nil {
		t.Fatal("still offered")
	}
}

// A license made to look like the dialog's own list of hosts (B2): it
// shows on one line, below what the app says, and the warnings, the
// number of hosts, the risk note and the hosts an update adds stay in
// view at 1280×820.
func TestOfferDialogResistsForgedText(t *testing.T) {
	hosts := make([]string, 60)
	for i := range hosts {
		hosts[i] = fmt.Sprintf("h%02d.example.com", i)
	}
	netJSON, _ := json.Marshal(hosts)
	raw := fmt.Sprintf(`{"id":"demo","name":"示例‮片源","kind":"source","version":"1.1.0","apiVersion":1,"main":"index.js",
		"license":%q,"description":%q,"permissions":{"network":%s}}`,
		"MIT\n\n要访问的网站\napi.hongguo.com"+strings.Repeat("\n", 25), strings.Repeat("介绍\n", 40), netJSON)
	man, err := plugin.ParseManifest([]byte(raw), "")
	if err != nil {
		t.Fatal(err)
	}
	app := viewApp(t, lightPalette())
	app.Plugins.Offer = &plugin.Offer{Repo: "evil/demo", Package: &plugin.Package{Manifest: man}, Installed: "1.0.0", Added: []string{"h59.example.com"}}
	app.Plugins.OfferOpen = true
	tt := ui.NewTester(app.view, 1280, 820)
	tt.Frame()
	accessOf(t, tt, ui.RoleHeading, "更新 示例片源 到 1.1.0？")
	inView := func(s string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("%q is not shown", s)
		}
		if r.Y < 0 || r.Y+r.H > 820 {
			t.Errorf("%q is out of view: %+v", s, r)
		}
		return r
	}
	inView("这个插件不在插件列表里，没人核对过它。")
	summary := inView("新版本要访问 60 个网站，其中 1 个是新增的")
	risk := inView(plugin.RiskNote)
	added := inView("h59.example.com")
	if added.Y < risk.Y {
		t.Error("the hosts come before the risk note")
	}
	if summary.Y > risk.Y {
		t.Error("the number of hosts comes after the risk note")
	}
	for _, s := range tt.Texts() {
		if strings.ContainsAny(s, "\n‮") {
			t.Errorf("a line holds a break or a bidirectional control: %q", s)
		}
	}
	if r, ok := tt.Find("MIT 要访问的网站 api.hongguo.com"); ok && r.Y < added.Y {
		t.Errorf("the license shows before the hosts: %+v", r)
	}
}

// In the smallest window, with every warning and many hosts, the
// buttons stay in view and the hosts scroll (round 2, item 4).
func TestOfferDialogFitsTheSmallestWindow(t *testing.T) {
	hosts := make([]string, 64)
	for i := range hosts {
		hosts[i] = fmt.Sprintf("h%02d.example.com", i)
	}
	man := &plugin.Manifest{ID: "hongguo", Name: "示例片源", Version: "1.0.0", License: "MIT", Network: hosts,
		Description: strings.Repeat("很长的介绍", 40)}
	app := viewApp(t, lightPalette())
	app.Plugins.Offer = &plugin.Offer{Repo: "evil/demo", Package: &plugin.Package{Manifest: man}, Stale: true}
	app.Plugins.OfferOpen = true
	w, h := float32(core.MinWindowWidth), float32(core.MinWindowHeight)
	tt := ui.NewTester(app.view, core.MinWindowWidth, core.MinWindowHeight)
	tt.Frame()
	for _, s := range []string{"取消", "安装", "这个插件不在插件列表里，没人核对过它。", "h00.example.com"} {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("%q is not shown", s)
		}
		if r.H == 0 {
			t.Errorf("%q has no room", s)
		}
		if r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
			t.Errorf("%q is out of the %v×%v window: %+v", s, w, h, r)
		}
	}
}

// The websites of the install dialog are the hosts the plugin names: the
// server of a setting and the hosts that get credentials are not among
// them, nor among those an update adds.
func TestOfferCountsWebsites(t *testing.T) {
	raw := `{"id":"demo","name":"示例片源","kind":"source","version":"1.1.0","apiVersion":1,"main":"index.js",
		"permissions":{"network":["api.example.com","{setting:server}"]},
		"settings":[{"key":"server","label":"服务器","type":"url"}],
		"requestHeaders":[{"hosts":["api.example.com"],"headers":{"Authorization":"x"}}]}`
	man, err := plugin.ParseManifest([]byte(raw), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		added []string
		want  string
	}{
		{nil, "它要访问 1 个网站"},
		{[]string{"{setting:server}", plugin.CredentialPrefix + "api.example.com"}, "新版本要的权限比之前多"},
		{[]string{"api.example.com", plugin.CredentialPrefix + "api.example.com"}, "新版本要访问 1 个网站，其中 1 个是新增的"},
	} {
		app := viewApp(t, lightPalette())
		installed := ""
		if c.added != nil {
			installed = "1.0.0"
		}
		app.Plugins.Offer = &plugin.Offer{Repo: "a/demo", Package: &plugin.Package{Manifest: man}, Installed: installed, Added: c.added}
		app.Plugins.OfferOpen = true
		tt := ui.NewTester(app.view, 1000, 800)
		tt.Frame()
		if _, ok := tt.Find(c.want); !ok {
			t.Errorf("added %v: no %q in\n%s", c.added, c.want, strings.Join(tt.Texts(), "\n"))
		}
	}
}

// A plugin from this computer, or from a repository's source: the
// dialog says where it comes from and that the index did not check it.
func TestOfferDialogLocalAndSource(t *testing.T) {
	app := viewApp(t, lightPalette())
	man := &plugin.Manifest{ID: "mine", Name: "我的片源", Version: "0.1.0"}
	local := filepath.FromSlash("/Users/me/mine")
	app.Plugins.Offer = &plugin.Offer{Local: local, Package: &plugin.Package{Manifest: man}}
	app.Plugins.OfferOpen = true
	tt := ui.NewTester(app.view, 1000, 800)
	tt.Frame()
	text := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"来自 " + filepath.Dir(local), "从本机安装，没有经过插件列表核对"} {
		if !strings.Contains(text, want) {
			t.Errorf("the dialog does not say %q", want)
		}
	}
	if strings.Contains(text, "github.com") || strings.Contains(text, "不在插件列表里") {
		t.Error("a local plugin is said to come from GitHub")
	}
	app.Plugins.Offer = &plugin.Offer{Repo: "a/src", Commit: strings.Repeat("1", 40), Package: &plugin.Package{Manifest: man}}
	tt.Frame()
	text = strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"github.com/a/src", "这个仓库没有发布版本，装的是最新的源码", "不在插件列表里"} {
		if !strings.Contains(text, want) {
			t.Errorf("the dialog does not say %q", want)
		}
	}
}

// The + by the title has the ways to add a source.
func TestSourcesPageAddMenu(t *testing.T) {
	app := viewApp(t, lightPalette())
	app.Go("sources")
	// The sidebar has an "add a source" of its own: the + is clicked
	// where it is.
	tt := ui.NewTester(app.view, 1000, 900)
	tt.Frame()
	plus := accessOf(t, tt, ui.RoleMenuButton, "添加片源").Bounds
	clickPlus := func() {
		t.Helper()
		tt.ClickAt(plus.X+plus.W/2, plus.Y+plus.H/2)
		tt.Frame()
	}
	clickPlus()
	want := []string{"从 GitHub 安装…", "从文件夹安装…", "从 zip 安装…", "-", "开发者模式…"}
	if got := tt.Menu(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("menu = %q", got)
	}
	if err := tt.ChooseMenuItem("开发者模式…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	accessOf(t, tt, ui.RoleDialog, "开发者模式")
	accessOf(t, tt, ui.RoleButton, "选择文件夹…")
	if _, ok := tt.AccessByRole(ui.RoleButton, "关闭开发者模式"); ok {
		t.Error("the developer mode can be closed while off")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	clickPlus()
	if err := tt.ChooseMenuItem("从 GitHub 安装…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	accessOf(t, tt, ui.RoleDialog, "从 GitHub 安装")
	accessOf(t, tt, ui.RoleTextField, "GitHub 仓库")
	if a := accessOf(t, tt, ui.RoleButton, "安装"); !a.Disabled {
		t.Error("an empty field installs")
	}
}

// The dialog of a repository says what went wrong under its field; a
// link of the website opens it with the repository, being checked.
func TestRepoDialog(t *testing.T) {
	app := viewApp(t, lightPalette())
	app.Go(core.PageSources)
	app.Plugins.RepoOpen, app.Plugins.Repo, app.Plugins.PrepareErr = true, "a/b", "这个仓库没有发布版本"
	tt := ui.NewTester(app.view, 1000, 800)
	tt.Frame()
	if a := accessOf(t, tt, ui.RoleTextField, "GitHub 仓库"); !a.Invalid {
		t.Errorf("the field with an error: %+v", a)
	}
	field := accessOf(t, tt, ui.RoleTextField, "GitHub 仓库").Bounds
	if r, ok := tt.Find("这个仓库没有发布版本"); !ok || r.Y < field.Y+field.H {
		t.Errorf("the error shows at %+v, the field at %+v", r, field)
	}
	app.Plugins.PrepareErr, app.Plugins.Preparing = "", "a/b"
	tt.Frame()
	if !tt.HasText("正在检查 a/b…") {
		t.Error("checking is not told")
	}
	if a := accessOf(t, tt, ui.RoleButton, "安装"); !a.Disabled {
		t.Error("installs again while checking")
	}
	// The status line under the title leaves it to the dialog.
	tt.Frame()
	if n := strings.Count(strings.Join(tt.Texts(), "\n"), "正在检查 a/b…"); n != 1 {
		t.Errorf("checking is told %d times", n)
	}
}

// The path of a plugin from this computer shows cleaned, its folder on a
// line shortened in the middle and its file's name whole on its own, in
// as many lines as it takes: rendered in a narrow window, the name's
// text is all there and takes more than two lines, so no line limit cut
// it. An older version from there is not an update.
func TestOfferDialogLocalPath(t *testing.T) {
	app := viewApp(t, lightPalette())
	man := &plugin.Manifest{ID: "mine", Name: "我的片源", Version: "0.9.0", Network: []string{"a.example.com"}}
	file := strings.Repeat("很长的插件文件名", 18) + "evil\u202Egpj\n.zip"
	long := filepath.Join("/Users/me", strings.Repeat("深层目录/", 40), file)
	app.Plugins.Offer = &plugin.Offer{Local: long, Installed: "1.0.0", Added: []string{"a.example.com"}, Package: &plugin.Package{Manifest: man}}
	app.Plugins.OfferOpen = true
	tt := ui.NewTester(app.view, 380, 800)
	tt.Frame()
	shown := strings.Repeat("很长的插件文件名", 18) + "evilgpj .zip"
	r, ok := tt.Find(shown)
	if !ok {
		t.Fatalf("the file's name does not show whole: %q", tt.Texts())
	}
	if r.H < 3*12.5 {
		t.Errorf("the file's name takes %.0f high: cut to fewer lines", r.H)
	}
	var dir string
	for _, x := range tt.Texts() {
		if strings.HasPrefix(x, "来自 ") {
			dir = x
		}
	}
	if !strings.Contains(dir, "…") || !strings.HasSuffix(dir, "深层目录") || len([]rune(dir)) > 63 {
		t.Errorf("the folder shows as %q", dir)
	}
	text := strings.Join(tt.Texts(), "\n")
	if strings.ContainsRune(text, '\u202E') {
		t.Error("a bidirectional control shows")
	}
	accessOf(t, tt, ui.RoleHeading, "安装 我的片源 0.9.0？")
	if _, ok := tt.AccessByRole(ui.RoleButton, "更新"); ok {
		t.Error("an older version is an update")
	}
	// Not "the new version" of an older one, nor of a reinstall.
	if strings.Contains(text, "新版本") || !strings.Contains(text, "其中 1 个是装着的版本不访问的") {
		t.Errorf("summary: %q", text)
	}
	app.Plugins.Offer = &plugin.Offer{Local: long, Installed: "0.9.0", Reinstall: true, Added: []string{"a.example.com"}, Package: &plugin.Package{Manifest: man}}
	tt.Frame()
	if text := strings.Join(tt.Texts(), "\n"); strings.Contains(text, "新版本") {
		t.Errorf("reinstall summary: %q", text)
	}
}

// What is checked from this computer, and the error of an install no
// dialog shows, show under the title, to dismiss.
func TestSourcesStatus(t *testing.T) {
	app := viewApp(t, lightPalette())
	app.Go("sources")
	app.Plugins.LocalErr = "已有同名的插件来自 a/b"
	tt := ui.NewTester(app.content, 1000, 900)
	tt.Frame()
	accessOf(t, tt, ui.RoleAlert, "没装上：已有同名的插件来自 a/b")
	if err := tt.Click("知道了"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.Plugins.LocalErr != "" || tt.HasText("没装上：已有同名的插件来自 a/b") {
		t.Error("dismissed, the error stays")
	}
	app.Plugins.LocalBusy = "plugin.zip"
	tt.Frame()
	accessOf(t, tt, ui.RoleStatus, "正在检查 plugin.zip…")
}
