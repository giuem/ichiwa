package media

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/giuem/ichiwa/internal/netguard"
	"github.com/giuem/ichiwa/internal/source"
)

// The user's server of a plugin's settings serves its media from
// loopback, with the plugin's request headers for media: an mp4 and an
// HLS stream, every request of the proxy included. A stream's own
// headers win; none of the plugin's go to another host after a redirect,
// and another address inside stays out of reach.
func TestUserServerMedia(t *testing.T) {
	defer func(v bool) { hlsPlays = v }(hlsPlays)
	hlsPlays = true
	var mu sync.Mutex
	seen := map[string]string{}
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the inside server got %s", r.URL)
	}))
	defer inside.Close()
	var nas *httptest.Server
	nas = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path] = fmt.Sprintf("auth=%s key=%s stream=%s", r.Header.Get("Authorization"), r.Header.Get("X-Key"), r.Header.Get("X-Stream"))
		mu.Unlock()
		switch r.URL.Path {
		case "/v.mp4":
			io.WriteString(w, mp4Bytes)
		case "/inside.mp4":
			http.Redirect(w, r, inside.URL+"/v.mp4", http.StatusFound)
		case "/index.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			fmt.Fprintf(w, "#EXTM3U\n#EXTINF:4,\nseg1.ts\n#EXTINF:4,\n%s/seg2.ts\n", inside.URL)
		case "/seg1.ts":
			w.Header().Set("Content-Type", "video/mp2t")
			io.WriteString(w, "segment")
		default:
			http.NotFound(w, r)
		}
	}))
	defer nas.Close()
	server, err := netguard.ParseServer(nas.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetGuard(&netguard.Guard{Lookup: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}})
	mgr.SetPolicy(func(id string) Policy {
		return Policy{
			Net: netguard.Policy{Hosts: netguard.Hosts{"cdn.example.test"}, Servers: []netguard.Server{server}},
			Headers: func(u *url.URL) map[string]string {
				if server.Matches(u) {
					return map[string]string{"Authorization": "Bearer t0k", "X-Key": "plugin", "X-Stream": "plugin"}
				}
				return nil
			},
		}
	})
	play := func(path string, c source.Container) Resolver {
		return func(context.Context, source.PlayPrefer) (*source.Playback, error) {
			return &source.Playback{Streams: []source.Stream{{URL: nas.URL + path, Container: c, Headers: map[string]string{"X-Stream": "own"}}}}, nil
		}
	}
	if path, err := mgr.Episode(context.Background(), "p", "m", "mp4", play("/v.mp4", source.ContainerMP4)); err != nil || path == "" {
		t.Fatalf("mp4 = %q, %v", path, err)
	}
	if got := seen["/v.mp4"]; got != "auth=Bearer t0k key=plugin stream=own" {
		t.Errorf("mp4 headers: %s", got)
	}
	if _, err := mgr.Episode(context.Background(), "p", "m", "inside", play("/inside.mp4", source.ContainerMP4)); err == nil {
		t.Error("a redirect inside was followed")
	}
	_, port, _ := net.SplitHostPort(inside.Listener.Addr().String())
	if _, err := mgr.Episode(context.Background(), "p", "m", "name", streams("http://cdn.example.test:"+port+"/v.mp4")); err == nil {
		t.Error("a declared name resolving inside downloaded")
	}

	it, err := mgr.Open(context.Background(), "p", "m", "hls", play("/index.m3u8", source.ContainerHLS))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(it.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(body), inside.URL) {
		t.Errorf("the playlist names the inside server:\n%s", body)
	}
	var seg string
	for _, l := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(l, "http://127.0.0.1") {
			seg = l
			break
		}
	}
	resp, err = http.Get(seg)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "segment" {
		t.Fatalf("segment = %q", b)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, p := range []string{"/index.m3u8", "/seg1.ts"} {
		if got := seen[p]; got != "auth=Bearer t0k key=plugin stream=own" {
			t.Errorf("%s headers: %s", p, got)
		}
	}
	mu.Unlock()
	defer mu.Lock()

	// A change of the source's settings forgets its episodes and stops
	// its streams; another source keeps its own.
	path, _ := mgr.Episode(context.Background(), "p", "m", "mp4", play("/v.mp4", source.ContainerMP4))
	other, err := mgr.Episode(context.Background(), "q", "m", "mp4", play("/v.mp4", source.ContainerMP4))
	if err != nil {
		t.Fatal(err)
	}
	mgr.ForgetSource("p")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the episode stayed: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("another source's episode went: %v", err)
	}
	resp, err = http.Get(seg)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Error("the stream plays on after its source's settings changed")
	}
}
