package app

import (
	"github.com/giuem/ichiwa/internal/library"
	"github.com/giuem/ichiwa/internal/plugin"
)

// The versions before plugins had Hongguo built in; their records moved
// over to the source library.LegacySource, which its plugin is. Until it
// is installed, the app asks for it: once by itself, and then from the
// guide and the records it can't open.

// legacyName is what the app called the source of those records.
const legacyName = "红果短剧"

// LegacyMissing tells the user has records of the source of the versions
// before plugins, which is not installed.
func (app *App) LegacyMissing() bool {
	id := library.LegacySource
	if _, ok := app.Installed(id); ok || app.Sources.Get(id) != nil {
		return false
	}
	for ref := range app.Lib.History {
		if ref.Source == id {
			return true
		}
	}
	for ref := range app.Lib.Follows {
		if ref.Source == id {
			return true
		}
	}
	return false
}

// InstallLegacy shows the install of the plugin the records of the
// versions before plugins are of, for the user to agree to.
func (app *App) InstallLegacy() { app.installLegacy(false) }

func (app *App) installLegacy(quiet bool) {
	repo := plugin.ReservedIDs[library.LegacySource]
	if app.Plugins.Offer == nil && app.Plugins.Preparing == "" {
		app.Plugins.Repo = repo
	}
	app.prepareInstall(repo, quiet)
}

// AskLegacy asks, at a launch after the update, to install the plugin of
// the records of the versions before plugins, until the dialog showed
// once; the index reading again after it could not asks again. The guide
// tells when it can't. The window calls it at launch, unless a link
// opened it, which asks for its own plugin.
func (app *App) AskLegacy() {
	if app.Lib.LegacyAsked || !app.LegacyMissing() || app.LegacyBlocked() {
		return
	}
	app.installLegacy(true)
}

// LegacyBlocked tells the index took off the plugin of the records of
// the versions before plugins.
func (app *App) LegacyBlocked() bool {
	id := library.LegacySource
	return app.Plugins.Index.Blocks(plugin.ReservedIDs[id], id)
}

// InstallRepo is the repository the plugin id installs from: the one
// the app binds it to, or the index's; "" when neither knows it, or the
// index blocks it.
func (app *App) InstallRepo(id string) string {
	idx := app.Plugins.Index
	repo := plugin.ReservedIDs[id]
	if repo == "" {
		if e := idx.ByID(id); e != nil && e.Installable() {
			repo = e.Repo
		}
	}
	if repo == "" || idx.Blocks(repo, id) {
		return ""
	}
	return repo
}
