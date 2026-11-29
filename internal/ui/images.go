package ui

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/giuem/ichiwa/internal/source"
)

// Posters loads cover images in the background and keeps them as bitmaps.
// Get and its map are used on the main thread only.
type Posters struct {
	dir     string
	http    *http.Client
	slots   chan struct{}
	entries map[string]*poster
	redraw  func()
	// route returns the client for an image of a source, which adds
	// the headers it needs; nil takes the plain client, as in tests.
	route func(sourceID, url string) *http.Client
	// scale is the screen's scale, for the {size} of an image URL.
	scale float64
	// tick counts the lookups, for the least recently used entry; max
	// bounds the entries kept in memory (maxPosterEntries when 0).
	tick uint64
	max  int
	// diskLimit bounds the bytes of the folder (posterDiskLimit when
	// 0); writes counts the files written since it was trimmed.
	diskLimit int64
	writes    atomic.Int32
}

const (
	// maxPosterEntries bounds the images kept in memory: a few screens
	// of covers, decoded.
	maxPosterEntries = 400
	// posterDiskLimit bounds the images kept on disk.
	posterDiskLimit = 256 << 20
	// trimEvery is how many images are written between trims of the
	// folder.
	trimEvery = 64
)

// posterWidth is the most points a cover shows wide.
const posterWidth = 240

// sized is url with its {size}, if any, filled in for an image shown
// width points wide (§6).
func (p *Posters) sized(url string, width float64) string {
	if !source.HasImageSize(url) {
		return url
	}
	scale := p.scale
	if scale <= 0 {
		scale = 2
	}
	return source.SizedImage(url, source.ImagePixels(width, scale))
}

type poster struct {
	bmp    *ui.Bitmap
	img    *image.RGBA
	failed bool
	used   uint64 // Posters.tick when last looked up
}

func newPosters(cacheDir string, redraw func()) *Posters {
	dir := filepath.Join(cacheDir, "posters")
	_ = os.MkdirAll(dir, 0o755)
	go trimPosterDir(dir, posterDiskLimit)
	return &Posters{
		dir:     dir,
		http:    &http.Client{Timeout: 30 * time.Second},
		slots:   make(chan struct{}, 8),
		entries: map[string]*poster{},
		redraw:  redraw,
	}
}

// posterKey is what keeps an image, in memory and on disk: the source
// it came from, whose headers and servers download it, and its URL, its
// {size} filled in, with its whole query (services tell images apart by
// their query too) but the parameters of a signature that changes on
// each fetch (signatureParam).
func posterKey(sourceID, url string) string {
	return sourceID + "\x00" + unsigned(url)
}

// signatureParam reports whether the query parameter name is one of a
// signed URL's that change on each fetch without changing the image:
// x-expires and x-signature (ByteDance's CDN), expires, signature and
// key-pair-id (CloudFront), and x-amz-* and x-goog-* (S3, Cloud
// Storage). Any case.
func signatureParam(name string) bool {
	name = strings.ToLower(name)
	switch name {
	case "x-expires", "x-signature", "expires", "signature", "key-pair-id":
		return true
	}
	return strings.HasPrefix(name, "x-amz-") || strings.HasPrefix(name, "x-goog-")
}

// unsigned is url without the parameters of its signature and its
// fragment; the other parameters stay as they are, in their order.
func unsigned(url string) string {
	url, _, _ = strings.Cut(url, "#")
	base, query, ok := strings.Cut(url, "?")
	if !ok {
		return url
	}
	var kept []string
	for _, kv := range strings.Split(query, "&") {
		name, _, _ := strings.Cut(kv, "=")
		if n, err := neturl.QueryUnescape(name); err == nil {
			name = n
		}
		if kv != "" && !signatureParam(name) {
			kept = append(kept, kv)
		}
	}
	if len(kept) == 0 {
		return base
	}
	return base + "?" + strings.Join(kept, "&")
}

// lookup is the entry of key, marked as used now, nil when there is none.
func (p *Posters) lookup(key string) *poster {
	e := p.entries[key]
	if e != nil {
		p.tick++
		e.used = p.tick
	}
	return e
}

// add keeps e for key, letting the least recently used entries go once
// there are more than max: down to seven eighths of it, so that it does
// not sort on every new image.
func (p *Posters) add(key string, e *poster) {
	p.tick++
	e.used = p.tick
	p.entries[key] = e
	limit := p.max
	if limit <= 0 {
		limit = maxPosterEntries
	}
	if len(p.entries) <= limit {
		return
	}
	keys := make([]string, 0, len(p.entries))
	for k := range p.entries {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return p.entries[keys[i]].used < p.entries[keys[j]].used })
	for _, k := range keys[:len(keys)-limit*7/8] {
		delete(p.entries, k)
	}
}

// Forget lets go of the images of the source sourceID kept in memory, as
// when its settings change: those that failed load again.
func (p *Posters) Forget(sourceID string) {
	prefix := sourceID + "\x00"
	for k := range p.entries {
		if strings.HasPrefix(k, prefix) {
			delete(p.entries, k)
		}
	}
}

// Get returns the bitmap of url, a cover of the source sourceID ("" for
// none: no plugin's headers or servers), or nil while it loads.
func (p *Posters) Get(sourceID, url string) *ui.Bitmap { return p.GetSized(sourceID, url, posterWidth) }

// GetSized returns the bitmap of url, of the source sourceID, shown
// width points wide, or nil while it loads.
func (p *Posters) GetSized(sourceID, url string, width float64) *ui.Bitmap {
	if url == "" {
		return nil
	}
	url = p.sized(url, width)
	key := posterKey(sourceID, url)
	if e := p.lookup(key); e != nil {
		return e.bmp
	}
	e := &poster{}
	p.add(key, e)
	go func() {
		p.slots <- struct{}{}
		img, err := p.load(sourceID, key, url)
		<-p.slots
		mygo.RunOnMain(func() {
			if err != nil {
				e.failed = true
				return
			}
			e.bmp, e.img = ui.NewBitmap(img), img
			p.redraw()
		})
	}()
	return nil
}

// Image returns the decoded cover of url, of the source sourceID, nil
// until it loaded.
func (p *Posters) Image(sourceID, url string) *image.RGBA {
	if e := p.lookup(posterKey(sourceID, p.sized(url, posterWidth))); e != nil {
		return e.img
	}
	return nil
}

// maxPosterBytes caps the download of one image.
const maxPosterBytes = 16 << 20

func (p *Posters) load(sourceID, key, url string) (*image.RGBA, error) {
	sum := sha1.Sum([]byte(key))
	file := filepath.Join(p.dir, hex.EncodeToString(sum[:]))
	data, err := os.ReadFile(file)
	if err == nil {
		// Used: the trim lets the least recently used go.
		if info, err := os.Stat(file); err == nil && time.Since(info.ModTime()) > time.Hour {
			now := time.Now()
			_ = os.Chtimes(file, now, now)
		}
	} else {
		client := p.http
		if p.route != nil {
			if c := p.route(sourceID, url); c != nil {
				client = c
			}
		}
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		resp, err := client.Do(req.WithContext(ctx))
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, maxPosterBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxPosterBytes {
			return nil, fmt.Errorf("image larger than %d bytes", maxPosterBytes)
		}
		if os.WriteFile(file, data, 0o644) == nil && p.writes.Add(1)%trimEvery == 0 {
			limit := p.diskLimit
			if limit <= 0 {
				limit = posterDiskLimit
			}
			trimPosterDir(p.dir, limit)
		}
	}
	// Posters show at most posterWidth points wide, twice that in
	// pixels.
	return decodePoster(data, 2*posterWidth)
}

// ForgetImages lets go of the images of the source sourceID kept in
// memory: the app calls it when the source's settings change.
func (app *App) ForgetImages(sourceID string) {
	if app.posters != nil {
		app.posters.Forget(sourceID)
	}
}

// trimPosterDir deletes the least recently used images of dir beyond
// limit bytes.
func trimPosterDir(dir string, limit int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		size int64
		mod  time.Time
	}
	var files []file
	var total int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, file{filepath.Join(dir, e.Name()), info.Size(), info.ModTime()})
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files {
		if total <= limit {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}
