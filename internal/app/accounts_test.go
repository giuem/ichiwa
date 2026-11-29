package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/giuem/ichiwa/internal/source"
	"github.com/giuem/ichiwa/internal/source/sourcetest"
)

func accountSource() *sourcetest.Source {
	s := navSource("acc", "home")
	s.InfoData.Name = "账号"
	s.InfoData.Capabilities = append(s.InfoData.Capabilities, source.CapAccount)
	s.SignInAccount = &source.Account{ID: "u", Name: "小明"}
	return s
}

// runUntil runs what comes back until ok holds.
func runUntil(t *testing.T, run func(time.Duration) bool, ok func() bool) {
	t.Helper()
	for !ok() {
		if !run(5 * time.Second) {
			t.Fatal("nothing came back")
		}
	}
}

func calls(s *sourcetest.Source, name string) int {
	n := 0
	for _, c := range slices.Clone(s.Calls) {
		if c == name {
			n++
		}
	}
	return n
}

// The account is asked for once and kept; a sign-in shows the source's
// prompt, keeps the account it returns and loads the pages that wanted
// it again; a sign-out asks for the account again.
func TestSignInAndOut(t *testing.T) {
	s := accountSource()
	prompted := make(chan struct{})
	finish := make(chan struct{})
	s.OnSignIn = func(ctx context.Context) (*source.Account, error) {
		source.SignInHostOf(ctx).Prompt(source.SignInPrompt{QR: "qr", Text: "扫码"})
		close(prompted)
		<-finish
		return s.SignInAccount, nil
	}
	needLogin := true
	s.OnCollection = func(_ context.Context, r source.CollectionRequest) (*source.CollectionPage, error) {
		if needLogin {
			return nil, source.NewError(source.ErrSignIn, "登录后才能看", nil)
		}
		return &source.CollectionPage{Items: []source.Card{{Kind: source.CardMedia, ID: "x", Title: "x"}}}, nil
	}
	app, run := cancelApp(t, s)
	if app.Account(s) != nil {
		t.Fatal("account before it is known")
	}
	runUntil(t, run, func() bool { return app.accountOf(s).known })
	app.Account(s)
	if calls(s, "account") != 1 || app.Account(s) != nil {
		t.Fatalf("calls %v", s.Calls)
	}

	cs := app.Col("home")
	app.Ensure(cs)
	runUntil(t, run, func() bool { return cs.Results.Err != "" })
	if cs.Results.Code != source.ErrSignIn {
		t.Fatalf("code = %q", cs.Results.Code)
	}

	app.SignIn("acc")
	if app.SigningIn == nil || app.SigningIn.Name != "账号" {
		t.Fatalf("signing in = %+v", app.SigningIn)
	}
	<-prompted
	runUntil(t, run, func() bool { return app.SigningIn.Prompt.QR != "" })
	if app.SigningIn.Prompt.Text != "扫码" {
		t.Errorf("prompt = %+v", app.SigningIn.Prompt)
	}
	needLogin = false
	close(finish)
	runUntil(t, run, func() bool { return app.SigningIn == nil })
	if a := app.Account(s); a == nil || a.Name != "小明" {
		t.Fatalf("account = %+v", a)
	}
	app.Ensure(cs)
	runUntil(t, run, func() bool { return cs.Results.Loaded })
	if cs.Results.Err != "" || len(cs.Results.Items) != 1 {
		t.Fatalf("after sign-in: %q %v", cs.Results.Err, cs.Results.Items)
	}

	app.SignOut("acc")
	runUntil(t, run, func() bool { return calls(s, "account") == 3 && app.accountOf(s).known })
	if app.Account(s) != nil || calls(s, "signOut") != 1 {
		t.Fatalf("after sign-out: %+v, %v", app.Account(s), s.Calls)
	}
}

// Canceling stops the source's sign-in; a failure stays in the window
// until it is closed.
func TestCancelSignIn(t *testing.T) {
	s := accountSource()
	started := make(chan struct{})
	ended := make(chan error, 1)
	s.OnSignIn = func(ctx context.Context) (*source.Account, error) {
		close(started)
		<-ctx.Done()
		ended <- ctx.Err()
		return nil, ctx.Err()
	}
	app, run := cancelApp(t, s)
	app.SignIn("acc")
	<-started
	app.CancelSignIn()
	if app.SigningIn != nil {
		t.Fatal("window stays")
	}
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	run(time.Second)
	if app.SigningIn != nil || app.Toast != "" {
		t.Fatalf("after cancel: %+v, toast %q", app.SigningIn, app.Toast)
	}

	s.OnSignIn = func(context.Context) (*source.Account, error) {
		return nil, source.NewError(source.ErrNetwork, "", nil)
	}
	app.SignIn("acc")
	runUntil(t, run, func() bool { return app.SigningIn.Err != "" })
	app.CancelSignIn()
	if app.SigningIn != nil {
		t.Fatal("failed window stays")
	}
}

// An episode locked for the signed in shows a way to sign in, and the
// drama loads again after.
func TestSignInForLockedEpisode(t *testing.T) {
	s := accountSource()
	locked := true
	s.OnMedia = func(_ context.Context, id string) (*source.Media, error) {
		ep := source.Episode{ID: "e1"}
		if locked {
			ep.Lock = source.LockLogin
		}
		return &source.Media{ID: id, Title: "剧", Episodes: []source.Episode{ep}}, nil
	}
	app, run := cancelApp(t, s)
	app.Open("acc", Card{Kind: source.CardMedia, ID: "m", Title: "剧"}, 0)
	runUntil(t, run, func() bool { return app.Watch.Detail != nil })
	if app.Watch.ErrCode != source.ErrSignIn {
		t.Fatalf("err %q code %q", app.Watch.Err, app.Watch.ErrCode)
	}
	locked = false
	app.SignIn("acc")
	runUntil(t, run, func() bool { return app.SigningIn == nil && calls(s, "media:m") == 2 })
	runUntil(t, run, func() bool { return app.Watch.Detail != nil })
	if app.Watch.ErrCode != "" || app.Watch.Detail.Episodes[0].Lock != source.LockNone {
		t.Fatalf("after sign-in: %q %q", app.Watch.Err, app.Watch.ErrCode)
	}
}
