package app

import (
	"context"
	"errors"
	"log"
	"sync"

	"github.com/giuem/ichiwa/internal/source"
)

// Sign-in (docs/plugin-design.md §8 登录): the account each source with
// the account capability is signed in to, asked of it once it is turned
// on and again after a sign-in or a sign-out; the sign-in window while a
// source signs in; and the pages that wanted the user signed in, which
// load again after.

// accountState is what the app knows of the account of a source.
type accountState struct {
	acct    *source.Account
	loading bool
	known   bool
	// failed is the last asking failed (offline, say): it is asked again
	// as the navigation loads again or the source shows again.
	failed bool
	gen    int // counts the changes, to drop a stale answer
}

// SigningIn is a sign-in under way: the sign-in window shows it.
type SigningIn struct {
	SourceID, Name string
	// Prompt is what the source asked the window to show.
	Prompt source.SignInPrompt
	// Web is set while the source's sign-in page shows in its own window.
	Web bool
	// Err is why the sign-in failed; the window shows it until closed.
	Err    string
	cancel context.CancelFunc
}

// SignInUI is what a sign-in needs of the window: ui sets it.
type SignInUI struct {
	// OpenURL opens a page in the user's browser.
	OpenURL func(url string) error
	// WebSignIn shows a sign-in page in a window of its own, with data
	// of its own forgotten once it closes, and returns the Cookie header
	// of o.CookiesOf once the cookies of o.Until are there (§8).
	WebSignIn func(ctx context.Context, o source.WebSignIn) (string, error)
}

var errNoWebSignIn = errors.New("这里不能打开登录网页")

// CanSignIn reports whether s signs in: it has the account capability.
func CanSignIn(s source.Source) bool { return s != nil && s.Info().Has(source.CapAccount) }

// accountOf is the state of the account of s, made when first asked for.
func (app *App) accountOf(s source.Source) *accountState {
	if app.accounts == nil {
		app.accounts = map[source.Source]*accountState{}
	}
	st := app.accounts[s]
	if st == nil {
		st = &accountState{}
		app.accounts[s] = st
	}
	return st
}

// Account is the account s is signed in to, nil when none is or it is
// not known yet. The first asking asks the source, of one turned on.
func (app *App) Account(s source.Source) *source.Account {
	if !CanSignIn(s) {
		return nil
	}
	st := app.accountOf(s)
	if !st.known && !st.loading {
		app.loadAccount(s)
	}
	return st.acct
}

// AccountKnown tells whether s said who is signed in, if anyone: until
// it has, the app offers neither to sign in nor out.
func (app *App) AccountKnown(s source.Source) bool {
	st := app.accounts[s]
	return st != nil && st.known
}

// loadAccount asks s for its account again: after it is turned on, a
// sign-in or a sign-out. A source turned off, or whose required settings
// are not filled in, is not asked (§14).
func (app *App) loadAccount(s source.Source) {
	if !CanSignIn(s) || !app.SourceOn(s.Info().ID) || app.NeedsSetup(s) {
		return
	}
	st := app.accountOf(s)
	st.gen++
	gen := st.gen
	st.loading = true
	async(app, func() (*source.Account, error) { return s.Account(context.Background()) }, func(a *source.Account, err error) {
		if st.gen != gen {
			return
		}
		st.loading, st.known = false, true
		st.failed = err != nil
		if err != nil {
			log.Printf("account of %s: %v", s.Info().ID, err)
			return // what it knew stays
		}
		st.acct = a
	})
}

// retryAccount asks s for its account again when the last asking
// failed.
func (app *App) retryAccount(s source.Source) {
	if st := app.accounts[s]; st != nil && st.failed && !st.loading {
		app.loadAccount(s)
	}
}

// forgetAccount drops what the app knows of the account of s: it is
// asked again when next shown.
func (app *App) forgetAccount(s source.Source) {
	if st := app.accounts[s]; st != nil {
		st.gen++ // an answer under way is dropped
	}
	delete(app.accounts, s)
}

// loadAccounts asks every source turned on for its account.
func (app *App) loadAccounts() {
	for _, s := range app.SourcesOn() {
		if CanSignIn(s) {
			app.loadAccount(s)
		}
	}
}

// setAccount keeps a for the source id, of every plugin of it loaded.
func (app *App) setAccount(id string, a *source.Account) {
	for _, s := range app.sourcesOf(id) {
		st := app.accountOf(s)
		st.gen++
		st.acct, st.known, st.loading, st.failed = a, true, false, false
	}
}

// sourcesOf are the sources of id loaded now: the one in use, and the
// installed one the developer mode's stands in for.
func (app *App) sourcesOf(id string) []source.Source {
	var out []source.Source
	if s := app.Sources.Get(id); s != nil {
		out = append(out, s)
	}
	if s := app.Sources.installedSource(id); s != nil && (len(out) == 0 || out[0] != s) {
		out = append(out, s)
	}
	return out
}

// SignIn signs in to the source id: the sign-in window shows until it
// is done, fails or is canceled (§8). One sign-in at a time.
func (app *App) SignIn(id string) {
	s := app.Sources.Get(id)
	if !CanSignIn(s) || app.SigningIn != nil && app.SigningIn.Err == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	si := &SigningIn{SourceID: id, Name: s.Info().Name, cancel: cancel}
	app.SigningIn = si
	ctx = source.WithSignInHost(ctx, &signInHost{app: app, si: si})
	async(app, func() (*source.Account, error) { return s.SignIn(ctx) }, func(a *source.Account, err error) {
		canceled := ctx.Err() != nil || errors.Is(err, context.Canceled)
		cancel()
		if app.SigningIn != si {
			// Canceled from the window: the plugin may have kept its
			// credentials all the same, as one that had just signed in.
			for _, s := range app.sourcesOf(id) {
				app.loadAccount(s)
			}
			return
		}
		if canceled || err != nil {
			if canceled {
				app.SigningIn = nil
			} else {
				// The plugin's words, on one line (§13).
				si.Err, si.Web = source.CleanText(errText(err), 0), false
			}
			// The plugin may have kept or dropped its credentials.
			for _, s := range app.sourcesOf(id) {
				app.loadAccount(s)
			}
			return
		}
		app.SigningIn = nil
		app.setAccount(id, a)
		for _, s := range app.sourcesOf(id) {
			app.loadAccount(s) // §8: asked again after a sign-in
		}
		app.Toast = "已登录" + si.Name
		app.signedInOrOut(id, true)
	})
}

// CancelSignIn gives up the sign-in under way, or closes the window of
// one that failed.
func (app *App) CancelSignIn() {
	if si := app.SigningIn; si != nil {
		si.cancel()
		app.SigningIn = nil
	}
}

// SignOut signs out of the source id, then asks it for its account
// again.
func (app *App) SignOut(id string) {
	s := app.Sources.Get(id)
	if !CanSignIn(s) {
		return
	}
	name := s.Info().Name
	async(app, func() (struct{}, error) { return struct{}{}, s.SignOut(context.Background()) }, func(_ struct{}, err error) {
		if err != nil {
			app.Toast = "退出登录失败：" + errText(err)
		} else {
			app.Toast = "已退出" + name
		}
		app.setAccount(id, nil)
		for _, s := range app.sourcesOf(id) {
			app.loadAccount(s)
		}
		app.signedInOrOut(id, false)
	})
}

// signedInOrOut loads again what the source id shows, now that who is
// signed in changed: what was kept of its pages goes, the lists kept for
// the next launch included (they may be the account's own); the source
// shown loads its navigation, search and pages again, staying on the
// page shown and the collections opened; and the player page of one of
// its dramas that wanted the user signed in opens again where it was.
func (app *App) signedInOrOut(id string, in bool) {
	app.forgetCaches(id)
	if app.Src != nil && app.Src.Info().ID == id {
		// What was asked before goes, the navigation included: an answer
		// of the account before does not come over the new.
		app.leaveSource()
		app.NavErr, app.NavCode = "", ""
		app.reloadNav(false)
		old := app.Search
		app.Search = &searchState{Query: old.Query}
		if old.Shown != "" {
			app.RunSearch(old.Shown)
		}
		app.warmed = false
		for _, cs := range app.cols {
			cs.forget()
		}
		for _, cs := range app.Stack {
			cs.forget()
		}
		if app.Page == PageSearch {
			app.ShowSearch()
		}
	}
	w := app.Watch
	if !in || w == nil || w.SourceID != id || !w.wantsSignIn() {
		return
	}
	if w.Detail == nil {
		// As asked, from where it was asked: a second sign-in keeps the
		// second the first kept.
		at := w.startAt
		app.openIn(w.SourceID, w.Show, w.asked, w.Seasons)
		app.Watch.startAt = at
		return
	}
	// The episode shown, from where it was.
	at := w.ResumeAt()
	app.openIn(w.SourceID, w.Show, w.Index, w.Seasons)
	app.Watch.startAt = at
}

// signInHost is the source.SignInHost of a sign-in: what the source asks
// to show goes to the window, from the source's goroutines.
type signInHost struct {
	app *App
	si  *SigningIn

	mu     sync.Mutex
	prompt source.SignInPrompt
	posted bool // a prompt waits for the UI thread
}

// Prompt keeps the latest prompt only: a plugin that prompts in a loop
// posts at most one at a time to the UI thread.
func (h *signInHost) Prompt(p source.SignInPrompt) {
	h.mu.Lock()
	h.prompt = p
	posted := h.posted
	h.posted = true
	h.mu.Unlock()
	if posted {
		return
	}
	h.app.dispatch(func() {
		h.mu.Lock()
		p := h.prompt
		h.posted = false
		h.mu.Unlock()
		if h.app.SigningIn == h.si {
			h.si.Prompt = p
		}
	})
}

func (h *signInHost) OpenURL(url string) error {
	if h.app.SignInUI.OpenURL == nil {
		return errNoWebSignIn
	}
	return h.app.SignInUI.OpenURL(url)
}

func (h *signInHost) WebSignIn(ctx context.Context, o source.WebSignIn) (string, error) {
	show := h.app.SignInUI.WebSignIn
	if show == nil {
		return "", errNoWebSignIn
	}
	h.app.dispatch(func() { h.si.Web = true })
	defer h.app.dispatch(func() { h.si.Web = false })
	return show(ctx, o)
}
