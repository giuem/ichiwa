package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An image is kept by its source and its URL: a {size} in the query
// keeps each size apart, as does any other query and each source; the
// parameters of a signature that changes on each fetch do not.
func TestPosterKey(t *testing.T) {
	p := &Posters{scale: 2}
	sized := "https://img.example/c.jpg?w={size}"
	small := posterKey("a", p.sized(sized, 50))
	large := posterKey("a", p.sized(sized, 240))
	if small == large {
		t.Errorf("two sizes share %q", small)
	}
	if small != "a\x00https://img.example/c.jpg?w=160" { // 50 points, at 2x, to the next size
		t.Errorf("key = %q", small)
	}
	if posterKey("a", "https://img.example/i?id=1") == posterKey("a", "https://img.example/i?id=2") {
		t.Error("images told apart by their query share a key")
	}
	if posterKey("a", "https://img.example/c.jpg") == posterKey("b", "https://img.example/c.jpg") {
		t.Error("two sources share a key")
	}
	for raw, want := range map[string]string{
		// Hongguo's covers: a new signature on each fetch.
		"https://p3.example/obj~tplv-resize:300.jpg?x-expires=1767225600&x-signature=abc%3D": "https://p3.example/obj~tplv-resize:300.jpg",
		"https://p3.example/c.jpg?w=300&x-expires=1&X-Signature=b&from=feed":                 "https://p3.example/c.jpg?w=300&from=feed",
		"https://b.s3.example/c.jpg?X-Amz-Date=1&X-Amz-Signature=2&X-Amz-Credential=3&v=2":   "https://b.s3.example/c.jpg?v=2",
		"https://d.cloudfront.example/c.jpg?Expires=1&Signature=2&Key-Pair-Id=3":             "https://d.cloudfront.example/c.jpg",
		"https://storage.example/c.jpg?X-Goog-Signature=1&X-Goog-Expires=2":                  "https://storage.example/c.jpg",
		"https://img.example/c.jpg?sign=1&t=2#top":                                           "https://img.example/c.jpg?sign=1&t=2",
		"https://img.example/c.jpg":                                                          "https://img.example/c.jpg",
	} {
		if got := posterKey("a", raw); got != "a\x00"+want {
			t.Errorf("%s: key %q, want %q", raw, strings.TrimPrefix(got, "a\x00"), want)
		}
	}
	if posterKey("a", "https://p3.example/c.jpg?x-expires=1&x-signature=a") != posterKey("a", "https://p3.example/c.jpg?x-expires=2&x-signature=b") {
		t.Error("a signed image fetched again is another image")
	}
}

// The images kept in memory are bounded: the least recently used go.
func TestPostersKeepRecentlyUsed(t *testing.T) {
	p := newPosters(t.TempDir(), func() {})
	p.max = 8
	for i := range 8 {
		p.add(fmt.Sprintf("k%d", i), &poster{})
	}
	p.lookup("k0") // used again: it stays
	p.add("k8", &poster{})
	if len(p.entries) > 8 {
		t.Fatalf("%d entries kept", len(p.entries))
	}
	if p.entries["k0"] == nil || p.entries["k8"] == nil {
		t.Error("an image used lately went")
	}
	if p.entries["k1"] != nil {
		t.Error("the least recently used stayed")
	}
}

// A change of a source's settings lets its images go, those that failed
// among them, and keeps the others'.
func TestPostersForget(t *testing.T) {
	p := newPosters(t.TempDir(), func() {})
	p.add(posterKey("a", "https://img.example/1.jpg"), &poster{failed: true})
	p.add(posterKey("ab", "https://img.example/1.jpg"), &poster{})
	p.add(posterKey("b", "https://img.example/1.jpg"), &poster{})
	app := &App{posters: p}
	app.ForgetImages("a")
	if p.entries[posterKey("a", "https://img.example/1.jpg")] != nil {
		t.Error("the failed image of a stayed")
	}
	if len(p.entries) != 2 {
		t.Errorf("entries = %d, want those of ab and b", len(p.entries))
	}
}

// The folder of images is bounded: the least recently used go.
func TestTrimPosterDir(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i, age := range []time.Duration{3, 2, 1} {
		f := filepath.Join(dir, fmt.Sprint(i))
		os.WriteFile(f, make([]byte, 60), 0o644)
		os.Chtimes(f, now.Add(-age*time.Hour), now.Add(-age*time.Hour))
	}
	trimPosterDir(dir, 100)
	for i, want := range []bool{false, false, true} {
		if _, err := os.Stat(filepath.Join(dir, fmt.Sprint(i))); (err == nil) != want {
			t.Errorf("file %d kept: %v, want %v", i, err == nil, want)
		}
	}
}

// Images downloaded trim the folder now and then.
func TestPostersTrimAsTheyLoad(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(buf.Bytes()) }))
	defer srv.Close()
	p := newPosters(t.TempDir(), func() {})
	p.diskLimit = int64(10 * buf.Len())
	for i := range trimEvery {
		u := fmt.Sprintf("%s/%d.png", srv.URL, i)
		if _, err := p.load("a", posterKey("a", u), u); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := os.ReadDir(p.dir)
	if len(files) > 10 {
		t.Errorf("%d images kept, over the limit", len(files))
	}
}
