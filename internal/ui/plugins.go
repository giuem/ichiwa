package ui

import (
	"github.com/egoist/mygo"

	core "github.com/giuem/ichiwa/internal/app"
)

// userLocale is the language the user reads first, for plugins, which
// may serve content in it; zh-CN when the system does not say.
func userLocale() string {
	if langs := mygo.App.PreferredLanguages(); len(langs) > 0 && langs[0] != "" {
		return langs[0]
	}
	return "zh-CN"
}

// pickDevFolder asks for a plugin folder and loads it.
func (app *App) pickDevFolder() {
	app.pick(mygo.OpenDialogOptions{
		Title:       "选择插件文件夹",
		Message:     "开发者模式：从文件夹加载插件，文件变化时自动重新加载",
		ButtonLabel: "加载",
		Directory:   true,
	}, app.loadDevFolder)
}

// loadDevFolder loads the plugin folder dir in the developer mode, and
// shows it.
func (app *App) loadDevFolder(dir string) {
	if err := app.LoadDev(dir); err != nil {
		app.Toast = "插件加载失败：" + err.Error()
		app.SaveDevSettings()
		return
	}
	// It shows in the sidebar, the source shown before keeping its
	// place; the sources page it was loaded from stays, its card on top.
	page := app.Page
	app.SetSourceOn(app.Dev.Plugin.Info().ID, true)
	app.SwitchSource(app.Dev.Plugin)
	if page == core.PageSources {
		app.Go(core.PageSources)
	}
	app.Toast = "已加载插件 " + app.Dev.Plugin.Info().Name
}
