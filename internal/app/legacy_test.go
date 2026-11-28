package app

import (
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

	app.askLegacy()
	until(func() bool { return st.Offer != nil || st.PrepareErr != "" })
	if o := st.Offer; o == nil || o.Manifest().ID != "hongguo" || o.Repo != "giuem/ichiwa-hongguo" || !app.Lib.LegacyAsked {
		t.Fatalf("offer %+v, asked %v, %q", st.Offer, app.Lib.LegacyAsked, st.PrepareErr)
	}
	app.CancelOffer()
	// Once is enough.
	app.askLegacy()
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
	app.askLegacy()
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
