package app

import (
	"errors"
	"os"

	"github.com/giuem/ichiwa/internal/plugin"
	"github.com/giuem/ichiwa/internal/source"
)

// The settings of plugins (docs/plugin-design.md §4): what the user fills
// in for a source, which the plugin reads with host.setting. The values
// are the plugin's own data, in its folder of data, gone with an
// uninstall.

// pluginsOf are the plugins of id loaded now: the one in use first, and
// the installed one the developer mode's stands in for, which share their
// data.
func (app *App) pluginsOf(id string) []*plugin.Plugin {
	var out []*plugin.Plugin
	if p, ok := app.Sources.Get(id).(*plugin.Plugin); ok {
		out = append(out, p)
	}
	if p, ok := app.Sources.installedSource(id).(*plugin.Plugin); ok && (len(out) == 0 || out[0] != p) {
		out = append(out, p)
	}
	return out
}

// SourceSettings are the settings of the source id's manifest, nil for a
// source without any.
func (app *App) SourceSettings(id string) []plugin.Setting {
	if ps := app.pluginsOf(id); len(ps) > 0 {
		return ps[0].Manifest().Settings
	}
	return nil
}

// Setting is the value of the setting key of the source id, "" when it
// has none.
func (app *App) Setting(id, key string) string {
	if ps := app.pluginsOf(id); len(ps) > 0 {
		return ps[0].Setting(key)
	}
	return ""
}

// SetSetting keeps value for the setting key of the source id, "" for
// none, and returns the value as kept (a url without its trailing "/").
// A value that changes forgets what the source showed: its pages load
// again, from the first item of its navigation (§4).
func (app *App) SetSetting(id, key, value string) (string, error) {
	ps := app.pluginsOf(id)
	if len(ps) == 0 {
		return "", errNoSource
	}
	before := ps[0].Setting(key)
	kept, err := ps[0].SetSetting(key, value)
	if err != nil {
		return "", err
	}
	// The other shares the file, and has the value in memory too.
	for _, p := range ps[1:] {
		_, _ = p.SetSetting(key, value)
	}
	if kept != before {
		app.forgetPages(id)
	}
	return kept, nil
}

var errNoSource = errors.New("没有这个片源")

// imageForgetter is a host that keeps images of the sources: it lets go
// of those of a source whose settings changed.
type imageForgetter interface {
	ForgetImages(sourceID string)
}

// forgetPages drops what the app showed of the source id and kept of it
// for the next launch, its lists and episodes; the HLS streams it plays
// stop. The source shown loads again from its first page.
func (app *App) forgetPages(id string) {
	app.forgetCaches(id)
	// The account may be another with other settings (another server).
	for _, s := range app.sourcesOf(id) {
		app.forgetAccount(s)
	}
	if app.Src != nil && app.Src.Info().ID == id {
		for len(app.Stack) > 0 {
			app.CloseCollection()
		}
		app.reloadSource(true)
	}
}

// forgetCaches drops what the app keeps of the source id's pages: what
// it showed of it while another showed, its lists kept for the next
// launch, its images and its episodes.
func (app *App) forgetCaches(id string) {
	delete(app.kept, id)
	// The images it showed, those that failed to load among them.
	if h, ok := app.host.(imageForgetter); ok {
		h.ForgetImages(id)
	}
	if app.Media != nil {
		app.Media.ForgetSource(id)
	}
	if app.CacheDir != "" {
		_ = os.RemoveAll(feedSourceDir(app.CacheDir, id))
	}
}

// NeedsSetup reports whether a required setting of s is not filled in:
// the app then shows no page of it, and calls none of its functions
// (§14).
func (app *App) NeedsSetup(s source.Source) bool {
	p, ok := s.(*plugin.Plugin)
	return ok && p.NeedsSetup()
}

// OpenSettings goes to the settings of the source id on the sources page,
// its card scrolled to and ringed, its first required setting not filled
// in focused: where a setup error points (§10, §14).
func (app *App) OpenSettings(id string) { app.ShowPlugin(id, true) }
