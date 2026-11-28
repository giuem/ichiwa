package app

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/giuem/ichiwa/internal/source"
	"github.com/giuem/ichiwa/internal/source/sourcetest"
)

// After the first page, the app warms a few other pages of the source one
// at a time, so the calls the user makes never queue behind them; a page
// that failed to warm loads again when shown, without an error.
func TestWarmIsLimited(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	var inFlight, most atomic.Int32
	var fail atomic.Bool
	fail.Store(true)
	nav := []string{"n1", "n2", "n3", "n4", "n5", "n6"}
	src := &sourcetest.Source{
		InfoData: source.Info{ID: "a", Capabilities: []source.Capability{source.CapSearch, source.CapSearchHome}},
		OnNavigation: func(context.Context) ([]source.NavItem, error) {
			items := make([]source.NavItem, len(nav))
			for i, n := range nav {
				items[i] = source.NavItem{ID: n, Title: n}
			}
			return items, nil
		},
		OnCollection: func(ctx context.Context, r source.CollectionRequest) (*source.CollectionPage, error) {
			mu.Lock()
			asked = append(asked, r.ID)
			mu.Unlock()
			if r.ID == "n1" {
				return &source.CollectionPage{Items: []source.Card{{Kind: source.CardMedia, ID: "x", Title: "x"}}}, nil
			}
			if fail.Load() && !source.IsBackground(ctx) {
				t.Errorf("warming %s as the user's", r.ID)
			}
			n := inFlight.Add(1)
			defer inFlight.Add(-1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			time.Sleep(30 * time.Millisecond)
			if fail.Load() {
				return nil, source.NewError(source.ErrNetwork, "网络不好", nil)
			}
			return &source.CollectionPage{Items: []source.Card{{Kind: source.CardMedia, ID: r.ID, Title: r.ID}}}, nil
		},
		OnSearchHome: func(ctx context.Context) (*source.CollectionPage, error) {
			if fail.Load() && !source.IsBackground(ctx) {
				t.Error("warming the search home as the user's")
			}
			n := inFlight.Add(1)
			defer inFlight.Add(-1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			time.Sleep(30 * time.Millisecond)
			if fail.Load() {
				return nil, source.NewError(source.ErrNetwork, "网络不好", nil)
			}
			return &source.CollectionPage{}, nil
		},
	}
	app, run := cancelApp(t, src)
	app.warmed = false
	app.UseSource(src)
	run(5 * time.Second)
	app.Ensure(app.Col(app.Page))
	for run(500 * time.Millisecond) {
	}
	mu.Lock()
	got := slices.Clone(asked)
	mu.Unlock()
	if !slices.Equal(got, []string{"n1", "n2", "n3"}) {
		t.Errorf("asked for %v, want the first page and two more", got)
	}
	if m := most.Load(); m > 1 {
		t.Errorf("%d warming calls at once", m)
	}
	cs := app.Col("n2")
	if cs.Results.Err != "" || cs.Results.Loaded {
		t.Fatalf("a page that failed to warm: err %q, loaded %v", cs.Results.Err, cs.Results.Loaded)
	}
	if app.Search.HotErr != "" || app.Search.Hot != nil {
		t.Errorf("a search home that failed to warm: err %q", app.Search.HotErr)
	}
	fail.Store(false)
	app.Go("n2")
	app.Ensure(cs)
	for run(300 * time.Millisecond) {
	}
	if len(cs.Results.Items) != 1 {
		t.Errorf("shown, the page has %d items", len(cs.Results.Items))
	}
	if app.ShowSearch(); app.Search.Hot == nil {
		for run(300 * time.Millisecond) {
		}
	}
	if app.Search.Hot == nil {
		t.Error("shown, the search home didn't load")
	}
}

// A page opened while it warms asks again as the user's, rather than wait
// for the call made ahead of need, which a source may keep queued; so
// does the search home. The warm call canceled, coming back before the
// user's, changes nothing: the page and the search home stay loading,
// and opening them again asks nothing more.
func TestOpeningWarmingPageAsksAsUser(t *testing.T) {
	entered := make(chan string, 8)
	pageGate, homeGate := make(chan struct{}), make(chan struct{}) // hold the user's calls
	var pages, homes atomic.Int32
	src := &sourcetest.Source{
		InfoData: source.Info{ID: "a", Capabilities: []source.Capability{source.CapSearch, source.CapSearchHome}},
		OnNavigation: func(context.Context) ([]source.NavItem, error) {
			return []source.NavItem{{ID: "n1", Title: "n1"}, {ID: "n2", Title: "n2"}}, nil
		},
		OnCollection: func(ctx context.Context, r source.CollectionRequest) (*source.CollectionPage, error) {
			if r.ID != "n1" {
				if source.IsBackground(ctx) {
					entered <- r.ID
					<-ctx.Done() // queued behind the user's calls
					return nil, ctx.Err()
				}
				pages.Add(1)
				<-pageGate
			}
			return &source.CollectionPage{Items: []source.Card{{Kind: source.CardMedia, ID: r.ID, Title: r.ID}}}, nil
		},
		OnSearchHome: func(ctx context.Context) (*source.CollectionPage, error) {
			if source.IsBackground(ctx) {
				entered <- "home"
				<-ctx.Done()
				return nil, ctx.Err()
			}
			homes.Add(1)
			<-homeGate
			return &source.CollectionPage{Sections: []source.Section{{Title: "热搜"}}}, nil
		},
	}
	app, run := cancelApp(t, src)
	app.warmed = false
	app.UseSource(src)
	run(5 * time.Second)
	app.Ensure(app.Col(app.Page))
	run(5 * time.Second)
	waitCall(t, entered, "n2")

	app.Go("n2")
	cs := app.Col("n2")
	app.Ensure(cs)
	// The warm call of n2, canceled, comes back and goes on to warm the
	// search home.
	for i := 0; len(entered) == 0 && i < 500; i++ {
		run(10 * time.Millisecond)
	}
	waitCall(t, entered, "home")
	if !cs.Results.Loading {
		t.Fatal("the warm call canceled ended the user's load")
	}
	app.Ensure(cs)
	if n := pages.Load(); n != 1 {
		t.Fatalf("the user asked for the page %d times", n)
	}
	close(pageGate)
	for len(cs.Results.Items) == 0 && run(time.Second) {
	}
	if len(cs.Results.Items) != 1 || cs.Results.Loading {
		t.Errorf("opened while warming, the page has %d items, loading %v", len(cs.Results.Items), cs.Results.Loading)
	}

	app.Go(PageSearch)
	app.ShowSearch()
	for run(300 * time.Millisecond) {
	}
	if !app.Search.hotBusy {
		t.Fatal("the warm call canceled ended the user's load of the search home")
	}
	app.ShowSearch()
	if n := homes.Load(); n != 1 {
		t.Fatalf("the user asked for the search home %d times", n)
	}
	close(homeGate)
	for app.Search.Hot == nil && run(time.Second) {
	}
	if app.Search.Hot == nil || app.Search.hotBusy {
		t.Errorf("opened while warming, the search home: hot %v, busy %v", app.Search.Hot, app.Search.hotBusy)
	}
}

// The error of the user's load of a page opened while it warms stays when
// the warm call canceled comes back after it.
func TestWarmCallBackLateKeepsUsersError(t *testing.T) {
	entered := make(chan string, 8)
	late := make(chan struct{}) // holds the warm call canceled
	src := &sourcetest.Source{
		InfoData: source.Info{ID: "a"},
		OnNavigation: func(context.Context) ([]source.NavItem, error) {
			return []source.NavItem{{ID: "n1", Title: "n1"}, {ID: "n2", Title: "n2"}}, nil
		},
		OnCollection: func(ctx context.Context, r source.CollectionRequest) (*source.CollectionPage, error) {
			switch {
			case r.ID == "n1":
				return &source.CollectionPage{Items: []source.Card{{Kind: source.CardMedia, ID: "x", Title: "x"}}}, nil
			case source.IsBackground(ctx):
				entered <- r.ID
				<-ctx.Done()
				<-late
				return nil, ctx.Err()
			}
			return nil, source.NewError(source.ErrNetwork, "网络不好", nil)
		},
	}
	app, run := cancelApp(t, src)
	app.warmed = false
	app.UseSource(src)
	run(5 * time.Second)
	app.Ensure(app.Col(app.Page))
	run(5 * time.Second)
	waitCall(t, entered, "n2")

	app.Go("n2")
	cs := app.Col("n2")
	app.Ensure(cs)
	for cs.Results.Err == "" && run(time.Second) {
	}
	if cs.Results.Err == "" {
		t.Fatal("the user's load never failed")
	}
	close(late)
	for run(300 * time.Millisecond) {
	}
	if cs.Results.Err == "" || !cs.Results.Loaded {
		t.Errorf("after the warm call came back: err %q, loaded %v", cs.Results.Err, cs.Results.Loaded)
	}
}

// A source that limits the rate stops the warming: it asks for no other
// page, nor the search home.
func TestWarmStopsWhenRateLimited(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	src := &sourcetest.Source{
		InfoData: source.Info{ID: "a", Capabilities: []source.Capability{source.CapSearch, source.CapSearchHome}},
		OnNavigation: func(context.Context) ([]source.NavItem, error) {
			return []source.NavItem{{ID: "n1", Title: "n1"}, {ID: "n2", Title: "n2"}, {ID: "n3", Title: "n3"}}, nil
		},
		OnCollection: func(ctx context.Context, r source.CollectionRequest) (*source.CollectionPage, error) {
			mu.Lock()
			asked = append(asked, r.ID)
			mu.Unlock()
			if r.ID == "n1" {
				return &source.CollectionPage{Items: []source.Card{{Kind: source.CardMedia, ID: "x", Title: "x"}}}, nil
			}
			e := source.NewError(source.ErrRateLimited, "请求太频繁", nil)
			e.RetryAfter = 30 * time.Second
			return nil, e
		},
		OnSearchHome: func(ctx context.Context) (*source.CollectionPage, error) {
			mu.Lock()
			asked = append(asked, "home")
			mu.Unlock()
			return &source.CollectionPage{}, nil
		},
	}
	app, run := cancelApp(t, src)
	app.warmed = false
	app.UseSource(src)
	run(5 * time.Second)
	app.Ensure(app.Col(app.Page))
	for run(300 * time.Millisecond) {
	}
	mu.Lock()
	got := slices.Clone(asked)
	mu.Unlock()
	if !slices.Equal(got, []string{"n1", "n2"}) {
		t.Errorf("asked for %v, want the warming to stop at the page limited", got)
	}
	// Shown, the page tells the wait.
	cs := app.Col("n2")
	app.Go("n2")
	app.Ensure(cs)
	if cs.Results.RetryWait() == 0 || cs.Results.Err == "" {
		t.Errorf("the page limited: err %q, wait %d", cs.Results.Err, cs.Results.RetryWait())
	}
}

// A page whose load the user asked for and that failed is not warmed
// after it: the warm would clear the error, and opening the page again
// would cancel the warm and leave it with neither cards nor "重试".
func TestWarmSkipsPageUserLoaded(t *testing.T) {
	entered := make(chan string, 8)
	release := make(chan struct{}) // holds the warm of n2
	src := &sourcetest.Source{
		InfoData: source.Info{ID: "a"},
		OnNavigation: func(context.Context) ([]source.NavItem, error) {
			return []source.NavItem{{ID: "n1", Title: "n1"}, {ID: "n2", Title: "n2"}, {ID: "n3", Title: "n3"}}, nil
		},
		OnCollection: func(ctx context.Context, r source.CollectionRequest) (*source.CollectionPage, error) {
			switch {
			case r.ID == "n1":
				return &source.CollectionPage{Items: []source.Card{{Kind: source.CardMedia, ID: "x", Title: "x"}}}, nil
			case source.IsBackground(ctx) && r.ID == "n2":
				entered <- r.ID
				<-release
				return &source.CollectionPage{Items: []source.Card{{Kind: source.CardMedia, ID: "y", Title: "y"}}}, nil
			case source.IsBackground(ctx):
				entered <- r.ID
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return nil, source.NewError(source.ErrNetwork, "网络不好", nil)
		},
	}
	app, run := cancelApp(t, src)
	app.warmed = false
	app.UseSource(src)
	run(5 * time.Second)
	app.Ensure(app.Col(app.Page))
	run(5 * time.Second)
	waitCall(t, entered, "n2")

	app.Go("n3")
	cs := app.Col("n3")
	app.Ensure(cs)
	for cs.Results.Err == "" && run(time.Second) {
	}
	if cs.Results.Err == "" {
		t.Fatal("the user's load never failed")
	}
	close(release)
	for run(300 * time.Millisecond) {
	}
	app.Ensure(cs)
	for run(300 * time.Millisecond) {
	}
	if r := &cs.Results; r.Err == "" && len(r.Items) == 0 {
		t.Errorf("n3 shows neither cards nor an error: loaded %v, loading %v", r.Loaded, r.Loading)
	}
}
