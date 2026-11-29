package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
)

// Account is the account a source is signed in to (§8 登录).
type Account struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image,omitempty"`
}

// Sign-in limits (§8).
const (
	MaxAccountNameRunes = 32
	MaxSignInQRBytes    = 1024
	MaxSignInTextRunes  = 80
)

// SignInPrompt is what the sign-in window shows while a source signs in:
// a QR code to scan, and a line that says what to do. Either may be empty.
type SignInPrompt struct {
	QR   string `json:"qr,omitempty"`
	Text string `json:"text,omitempty"`
}

// WebSignIn asks the app to show a sign-in page in a window of its own,
// apart from every other page and forgotten once it closes (§8).
type WebSignIn struct {
	// Source is the ID and Name of the source that asks, for the window.
	Source, Name string
	// URL is the page to sign in on, https.
	URL string
	// CookiesOf is the address whose cookies are the answer: those a
	// request to it would send.
	CookiesOf string
	// Until names the cookies that tell the user signed in: once all of
	// them are there, the window closes.
	Until []string
	// UserAgent replaces the page's user agent when set.
	UserAgent string
}

// SignInHost is what a source's SignIn may ask of the app while it runs:
// the app passes it in the context of the call (WithSignInHost). Its
// methods may be called from any goroutine.
type SignInHost interface {
	// Prompt shows p in the sign-in window, replacing what it showed.
	Prompt(p SignInPrompt)
	// OpenURL opens an https page in the user's browser.
	OpenURL(url string) error
	// WebSignIn shows the page of o and returns the Cookie header of
	// o.CookiesOf once the cookies o.Until names are all there. The user
	// closing the window returns ErrSignInClosed.
	WebSignIn(ctx context.Context, o WebSignIn) (string, error)
}

// ErrSignInClosed is what SignInHost.WebSignIn returns when the user
// closed the window: they gave up signing in.
var ErrSignInClosed = errors.New("登录窗口被关掉了")

type signInHostKey struct{}

// WithSignInHost returns ctx carrying h, for a call of SignIn.
func WithSignInHost(ctx context.Context, h SignInHost) context.Context {
	return context.WithValue(ctx, signInHostKey{}, h)
}

// SignInHostOf returns the SignInHost ctx carries, nil for none.
func SignInHostOf(ctx context.Context) SignInHost {
	h, _ := ctx.Value(signInHostKey{}).(SignInHost)
	return h
}

// DecodeAccount decodes and cleans what account() and signIn() return:
// an Account, or nil for null when null is allowed (account() of a source
// not signed in). An account without id or name fails as the plugin's
// error.
func DecodeAccount(raw []byte, allowNull bool, opts CleanOptions) (*Account, error) {
	if allowNull && rawIsNull(bytes.TrimSpace(raw)) {
		return nil, nil
	}
	top, err := parseJSONObject(raw)
	if err != nil {
		return nil, err
	}
	id, ok := validID(rawOptString(top, "id"))
	if !ok {
		return nil, NewError(ErrPlugin, "片源返回缺少必需字段", fmt.Errorf("missing or invalid required field %q", "id"))
	}
	name := truncateRunes(strings.TrimSpace(singleLine(rawOptString(top, "name"))), MaxAccountNameRunes)
	if name == "" {
		return nil, NewError(ErrPlugin, "片源返回缺少必需字段", fmt.Errorf("missing or invalid required field %q", "name"))
	}
	return &Account{ID: id, Name: name, Image: cleanURL(rawOptString(top, "image"), opts)}, nil
}

// singleLine replaces line breaks and other control characters with
// spaces.
func singleLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == ' ' || r == ' ' {
			return ' '
		}
		return r
	}, s)
}
