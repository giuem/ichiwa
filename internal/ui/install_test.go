package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/giuem/ichiwa/internal/plugin"
)

func testIndex() *plugin.Index {
	return &plugin.Index{Version: 1, Plugins: []plugin.IndexEntry{
		{ID: "future", Name: "未来片源", Kind: "music", Repo: "a/future", Version: "1.0.0", APIVersion: 2},
		{ID: "demo", Name: "示例片源", Description: "一句话介绍。", Kind: "source", Repo: "a/demo", Version: "1.2.0", APIVersion: 1},
	}}
}

// The sources page lists the plugins of the index, those this version
// cannot run without a way to install them, and takes a repository.
func TestSourcesPageLists(t *testing.T) {
	app := viewApp(t, lightPalette())
	app.Plugins.Index = testIndex()
	app.Go("sources")
	tt := ui.NewTester(app.content, 1000, 900)
	tt.Frame()
	accessOf(t, tt, ui.RoleList, "插件列表")
	accessOf(t, tt, ui.RoleButton, "安装示例片源")
	if _, ok := tt.AccessByRole(ui.RoleButton, "安装未来片源"); ok {
		t.Error("a plugin this version cannot run has an install button")
	}
	accessOf(t, tt, ui.RoleTextField, "GitHub 仓库")
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "以后可以在这里") {
		t.Error("the placeholder stays")
	}
	// An index that could not be read now is said to be old.
	app.Plugins.IndexStale, app.Plugins.IndexErr = true, "网络错误"
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "插件列表不是最新的") {
		t.Error("an old index is not told")
	}
	// No index at all: a way to try again.
	app.Plugins.Index = nil
	tt.Frame()
	accessOf(t, tt, ui.RoleButton, "重试")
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
	accessOf(t, tt, ui.RoleHeading, "更新“示例片源”？")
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
