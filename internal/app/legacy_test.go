package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/giuem/ichiwa/internal/source"
)

// A user of a version with Hongguo built in is asked once to install its
// plugin, which the records it can't open lead to as well; installed, it
// opens them.
func TestLegacyRecordsAskForPlugin(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "giuem/ichiwa-hongguo", "hongguo", "1.0.0")
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	st := &app.Plugins
	card := source.Card{Kind: source.CardMedia, ID: "7673855639302442008", Title: "满院亲戚全是上古大妖"}
	app.Lib.Progress("hongguo", card, "", 2, 60, 30, 90)
	if !app.LegacyMissing() || app.SourceName("hongguo") != "红果短剧" {
		t.Fatalf("missing %v, name %q", app.LegacyMissing(), app.SourceName("hongguo"))
	}

	app.AskLegacy()
	until(func() bool { return st.Offer != nil || st.PrepareErr != "" })
	if o := st.Offer; o == nil || o.Manifest().ID != "hongguo" || o.Repo != "giuem/ichiwa-hongguo" || !app.Lib.LegacyAsked {
		t.Fatalf("offer %+v, asked %v, %q", st.Offer, app.Lib.LegacyAsked, st.PrepareErr)
	}
	app.CancelOffer()
	// Once is enough.
	app.AskLegacy()
	if st.Preparing != "" || st.Offer != nil {
		t.Fatal("asked again")
	}

	// A record leads to the install.
	app.Open("hongguo", card, -1)
	u := app.Unavailable
	if u == nil || u.Installed || u.Repo != "giuem/ichiwa-hongguo" || u.Name != "测试片源" {
		t.Fatalf("unavailable = %+v", u)
	}
	app.Unavailable = nil
	app.PrepareInstall(u.Repo)
	until(func() bool { return st.Offer != nil })
	app.ConfirmOffer()
	until(func() bool { return !st.Installing })
	if app.SourceID() != "hongguo" || app.LegacyMissing() {
		t.Fatalf("source %q, missing %v: %q", app.SourceID(), app.LegacyMissing(), app.Toast)
	}
	if !app.Available("hongguo") {
		t.Fatal("the records' source is not available")
	}
}

// A new user, with no records, is not asked for Hongguo.
func TestNoLegacyRecordsAskNothing(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "giuem/ichiwa-hongguo", "hongguo", "1.0.0")
	app, _ := installApp(t, site, t.TempDir())
	app.Lib.Progress("other", source.Card{Kind: source.CardMedia, ID: "m"}, "e", 0, 1, 1, 2)
	app.AskLegacy()
	if app.LegacyMissing() || app.Plugins.Preparing != "" {
		t.Fatal("a user of no Hongguo records is asked for it")
	}
	// A record of a source neither the app nor the index knows leads
	// nowhere.
	app.Open("other", source.Card{Kind: source.CardMedia, ID: "m", Title: "剧"}, -1)
	if u := app.Unavailable; u == nil || u.Repo != "" || u.Name != "other" {
		t.Fatalf("unavailable = %+v", u)
	}
}

// The index can't be read at launch: the install asked for by itself
// fails quietly; once the index reads again, its error goes, and the
// install is asked for then, which leaves alone what the user typed in
// the field of the repository.
func TestLegacyAskedOnceIndexReads(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "giuem/ichiwa-hongguo", "hongguo", "1.0.0")
	site.down = true
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.Lib.Progress("hongguo", source.Card{Kind: source.CardMedia, ID: "m"}, "", 0, 10, 5, 60)
	app.AskLegacy()
	until(func() bool { return st.Preparing == "" })
	if st.PrepareErr == "" || st.Offer != nil || app.Lib.LegacyAsked || app.Toast != "" {
		t.Fatalf("error %q, offer %v, asked %v, toast %q", st.PrepareErr, st.Offer, app.Lib.LegacyAsked, app.Toast)
	}
	st.Repo = "owner/hal"
	site.mu.Lock()
	site.down = false
	site.mu.Unlock()
	app.RefreshIndex(true)
	until(func() bool { return st.Offer != nil })
	if st.PrepareErr != "" || st.Offer.Manifest().ID != "hongguo" || !app.Lib.LegacyAsked {
		t.Fatalf("error %q, offer %+v", st.PrepareErr, st.Offer)
	}
	if st.Repo != "owner/hal" {
		t.Fatalf("the field became %q", st.Repo)
	}
}

// A link the app is started with asks for its own plugin, not for
// Hongguo first; started without one, the app asks for Hongguo.
func TestLaunchLinkComesFirst(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "giuem/ichiwa-hongguo", "hongguo", "1.0.0")
	site.publish(t, "owner/a", "a", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	st := &app.Plugins
	app.Lib.Progress("hongguo", source.Card{Kind: source.CardMedia, ID: "m"}, "", 0, 10, 5, 60)
	app.Launch([]string{"ichiwa://install-plugin?repo=owner/a"})
	until(func() bool { return st.Offer != nil || st.PrepareErr != "" })
	if st.Offer == nil || st.Offer.Repo != "owner/a" || app.Lib.LegacyAsked {
		t.Fatalf("offer %+v, asked %v, %q", st.Offer, app.Lib.LegacyAsked, st.PrepareErr)
	}
	app.CancelOffer()

	app.Launch(nil)
	until(func() bool { return st.Offer != nil || st.PrepareErr != "" })
	if st.Offer == nil || st.Offer.Repo != "giuem/ichiwa-hongguo" || !app.Lib.LegacyAsked {
		t.Fatalf("offer %+v, asked %v, %q", st.Offer, app.Lib.LegacyAsked, st.PrepareErr)
	}
}

// Installed from a record, on the page of the records, Hongguo shows
// there, where the user goes on; installed from the guide, its first
// page shows.
func TestLegacyInstallStaysOnRecords(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "giuem/ichiwa-hongguo", "hongguo", "1.0.0")
	app, until := installApp(t, site, t.TempDir())
	card := source.Card{Kind: source.CardMedia, ID: "m", Title: "剧"}
	app.Lib.Progress("hongguo", card, "", 0, 10, 5, 60)
	app.Go(PageHistory)
	app.Open("hongguo", card, -1)
	app.Unavailable = nil
	installNow(t, app, until, "giuem/ichiwa-hongguo")
	if app.SourceID() != "hongguo" || app.Page != PageHistory {
		t.Fatalf("source %q, page %q", app.SourceID(), app.Page)
	}
	// Opening the record now goes on.
	app.Open("hongguo", card, -1)
	if app.Unavailable != nil || app.Watch == nil {
		t.Fatalf("unavailable %+v", app.Unavailable)
	}
	app.CloseWatch()
}

// Hongguo taken off the index installs from nowhere: neither the guide
// nor a record offers it.
func TestLegacyBlocked(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "giuem/ichiwa-hongguo", "hongguo", "1.0.0")
	site.index.Blocked.IDs = []string{"hongguo"}
	app, until := installApp(t, site, t.TempDir())
	card := source.Card{Kind: source.CardMedia, ID: "m", Title: "剧"}
	app.Lib.Progress("hongguo", card, "", 0, 10, 5, 60)
	app.RefreshIndex(true)
	until(func() bool { return !app.Plugins.IndexBusy })
	if !app.LegacyMissing() || !app.LegacyBlocked() || app.InstallRepo("hongguo") != "" {
		t.Fatalf("missing %v, blocked %v, repo %q", app.LegacyMissing(), app.LegacyBlocked(), app.InstallRepo("hongguo"))
	}
	app.Open("hongguo", card, -1)
	if u := app.Unavailable; u == nil || u.Repo != "" {
		t.Fatalf("unavailable = %+v", u)
	}
	app.AskLegacy()
	if app.Plugins.Preparing != "" {
		t.Fatal("a blocked plugin is asked for")
	}
}

// A record of a plugin installed that does not load says so, not that
// the plugin is missing.
func TestRecordOfBrokenPlugin(t *testing.T) {
	site := newFakeSite(t)
	site.publish(t, "giuem/ichiwa-hongguo", "hongguo", "1.0.0")
	dir := t.TempDir()
	app, until := installApp(t, site, dir)
	installNow(t, app, until, "giuem/ichiwa-hongguo")
	rec := mustRec(t, app, "hongguo")
	os.WriteFile(filepath.Join(dir, "plugins", "installed", rec.File), []byte("broken"), 0o600)
	again, _ := installApp(t, site, dir)
	card := source.Card{Kind: source.CardMedia, ID: "m", Title: "剧"}
	again.Lib.Progress("hongguo", card, "", 0, 10, 5, 60)
	if again.LegacyMissing() {
		t.Fatal("an installed Hongguo that does not load is asked for")
	}
	again.Open("hongguo", card, -1)
	if u := again.Unavailable; u == nil || !u.Broken || u.Installed || u.Repo != "" {
		t.Fatalf("unavailable = %+v", u)
	}
}
