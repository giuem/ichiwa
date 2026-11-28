package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/giuem/ichiwa/internal/plugin"
)

// topic marks the repositories of plugins.
const topic = "ichiwa-plugin"

// The rules of icons (§13).
const (
	maxIconBytes    = 1 << 20
	minIconSide     = 128
	maxIconSide     = 4096
	iconSide        = 256
	maxIconPNGBytes = 256 << 10
)

// Bounds of what the index holds (B3 of the review of #37): an entry
// larger than maxEntryBytes is left out, and entries go, those not
// listed before and then the largest first, until the index fits in
// maxIndexBytes, which the app reads.
var (
	maxEntryBytes = 32 << 10
	maxIndexBytes = plugin.MaxIndexBytes
)

// presetRegistry is what the registry starts with: the records of the
// versions of the app with Hongguo built in are of this id.
var presetRegistry = map[string]string{"hongguo": "giuem/ichiwa-hongguo"}

type config struct {
	Website, Registry, Blocklist string
	Token                        string
	// API and GitHub are https://api.github.com and https://github.com,
	// or a fake of them in tests.
	API, GitHub string
	Client      *http.Client
	Now         time.Time
	Log         func(format string, args ...any)
}

// blocklist is .github/plugin-index/blocklist.json; the reasons are for
// the maintainers.
type blocklist struct {
	Repos []struct {
		Repo   string `json:"repo"`
		Reason string `json:"reason"`
	} `json:"repos"`
	IDs []struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	} `json:"ids"`
}

// repoInfo is what the API tells of a repository.
type repoInfo struct {
	FullName  string    `json:"full_name"`
	CreatedAt time.Time `json:"created_at"`
	Private   bool      `json:"private"`
	Topics    []string  `json:"topics"`
}

// transient is a failure that says nothing of the plugin: a timeout, a
// 5xx, a rate limit. What the index had stays.
type transient struct{ error }

func (t transient) Unwrap() error { return t.error }

func isTransient(err error) bool {
	var t transient
	return errors.As(err, &t)
}

// errNotFound is an answer of 404.
var errNotFound = errors.New("not found")

// result is what became of a repository's latest release.
type result struct {
	info  repoInfo
	entry plugin.IndexEntry
	icon  []byte // the icon as the website serves it, nil for none
	err   error
}

type indexer struct {
	config
	complete bool // nothing failed for a reason other than the plugin's
}

func run(ctx context.Context, cfg config) (string, error) {
	ix := &indexer{config: cfg, complete: true}
	return ix.run(ctx)
}

func (ix *indexer) indexPath() string { return filepath.Join(ix.Website, "plugins.json") }
func (ix *indexer) iconDir() string   { return filepath.Join(ix.Website, "plugin-icons") }

func (ix *indexer) run(ctx context.Context) (string, error) {
	oldData, _ := os.ReadFile(ix.indexPath())
	old := &plugin.Index{Version: plugin.IndexVersion}
	if len(oldData) > 0 {
		var err error
		if old, err = plugin.ParseIndex(oldData); err != nil {
			return "", fmt.Errorf("%s: %w", ix.indexPath(), err)
		}
	}
	registry := map[string]string{}
	if data, err := os.ReadFile(ix.Registry); err == nil {
		if err := json.Unmarshal(data, &registry); err != nil {
			return "", fmt.Errorf("%s: %w", ix.Registry, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	for id, repo := range presetRegistry {
		if _, ok := registry[id]; !ok {
			registry[id] = repo
		}
	}
	var bl blocklist
	if data, err := os.ReadFile(ix.Blocklist); err == nil {
		if err := json.Unmarshal(data, &bl); err != nil {
			return "", fmt.Errorf("%s: %w", ix.Blocklist, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	// The repositories to look at: those of the topic, and those the
	// index has, which may have left it.
	found, err := ix.search(ctx)
	if err != nil {
		ix.Log("warning: search: %v", err)
		ix.complete = false
	}
	gone := map[string]bool{}
	for _, e := range old.Plugins {
		key := strings.ToLower(e.Repo)
		if _, ok := found[key]; ok {
			continue
		}
		info, err := ix.repo(ctx, e.Repo)
		switch {
		case errors.Is(err, errNotFound):
			gone[key] = true
		case err != nil:
			ix.Log("warning: %s: %v", e.Repo, err)
			ix.complete = false
		case info.Private || !slices.Contains(info.Topics, topic):
			gone[key] = true
		default:
			found[key] = info
		}
	}

	// What is blocked is neither downloaded nor registered: a blocked
	// repository must not take a new id.
	blocked := plugin.Blocked{Repos: []string{}, IDs: []string{}}
	for _, b := range bl.Repos {
		blocked.Repos = append(blocked.Repos, strings.ToLower(b.Repo))
	}
	for _, b := range bl.IDs {
		blocked.IDs = append(blocked.IDs, b.ID)
		if repo, ok := registry[b.ID]; ok {
			blocked.Repos = append(blocked.Repos, strings.ToLower(repo))
		}
	}
	slices.Sort(blocked.Repos)
	blocked.Repos = slices.Compact(blocked.Repos)
	slices.Sort(blocked.IDs)
	blocked.IDs = slices.Compact(blocked.IDs)
	idx := &plugin.Index{Version: plugin.IndexVersion, Blocked: blocked}
	isBlocked := func(e plugin.IndexEntry) bool { return idx.Blocks(e.Repo, e.ID) }

	results := map[string]*result{}
	for _, key := range slices.Sorted(maps.Keys(found)) {
		if idx.Blocks(key, "") {
			ix.Log("%s: blocked, skipped", found[key].FullName)
			continue
		}
		r := ix.release(ctx, found[key])
		if r.err == nil && idx.Blocks(key, r.entry.ID) {
			r.err = fmt.Errorf("the id %s is blocked", r.entry.ID)
		}
		if r.err != nil {
			if isTransient(r.err) {
				ix.complete = false
			}
			ix.Log("%s: %v", r.info.FullName, r.err)
		}
		results[key] = r
	}
	// New ids: the earliest repository to claim one gets it.
	claims := map[string][]*result{}
	for _, r := range results {
		if r.err != nil {
			continue
		}
		if _, ok := registry[r.entry.ID]; !ok {
			claims[r.entry.ID] = append(claims[r.entry.ID], r)
		}
	}
	for id, rs := range claims {
		sort.Slice(rs, func(i, j int) bool {
			if !rs[i].info.CreatedAt.Equal(rs[j].info.CreatedAt) {
				return rs[i].info.CreatedAt.Before(rs[j].info.CreatedAt)
			}
			return strings.ToLower(rs[i].info.FullName) < strings.ToLower(rs[j].info.FullName)
		})
		registry[id] = rs[0].info.FullName
		ix.Log("registered %s → %s", id, rs[0].info.FullName)
	}

	// The entries: what passed this run, else what the index had.
	oldByRepo := map[string]plugin.IndexEntry{}
	for _, e := range old.Plugins {
		oldByRepo[strings.ToLower(e.Repo)] = e
	}
	icons := map[string][]byte{} // new icons, by id; nil drops one
	byID := map[string]plugin.IndexEntry{}
	add := func(e plugin.IndexEntry) {
		if isBlocked(e) || !plugin.SameRepo(registry[e.ID], e.Repo) {
			return
		}
		if data, err := json.Marshal(e); err != nil || len(data) > maxEntryBytes {
			ix.Log("%s: the entry is over %d KiB, left out", e.Repo, maxEntryBytes>>10)
			return
		}
		if _, taken := byID[e.ID]; !taken {
			byID[e.ID] = e
		}
	}
	for key, r := range results {
		if r.err == nil && plugin.SameRepo(registry[r.entry.ID], r.info.FullName) {
			add(r.entry)
			icons[r.entry.ID] = r.icon
			continue
		}
		if r.err == nil {
			ix.Log("%s: id %s belongs to %s", r.info.FullName, r.entry.ID, registry[r.entry.ID])
		}
		if e, ok := oldByRepo[key]; ok {
			add(e)
		}
	}
	for key, e := range oldByRepo {
		if _, looked := results[key]; looked {
			continue
		}
		if gone[key] && ix.complete {
			ix.Log("%s: removed", e.Repo)
			continue
		}
		add(e)
	}
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		e := byID[id]
		path := filepath.Join(ix.iconDir(), id+".png")
		if icon, ok := icons[id]; ok {
			e.Icon = ""
			if icon != nil {
				if err := os.MkdirAll(ix.iconDir(), 0o755); err != nil {
					return "", err
				}
				if err := os.WriteFile(path, icon, 0o644); err != nil {
					return "", err
				}
				e.Icon = "plugin-icons/" + id + ".png"
			} else {
				_ = os.Remove(path)
			}
		} else if _, err := os.Stat(path); err != nil {
			e.Icon = ""
		}
		idx.Plugins = append(idx.Plugins, e)
	}
	if idx.Plugins == nil {
		idx.Plugins = []plugin.IndexEntry{}
	}
	// The index must stay readable, its blocklist above all.
	for {
		data, err := marshal(idx)
		if err != nil {
			return "", err
		}
		if len(data) <= maxIndexBytes {
			break
		}
		if len(idx.Plugins) == 0 {
			return "", fmt.Errorf("the index is over %d bytes with no plugin", maxIndexBytes)
		}
		// The plugins not listed before go first, then the largest:
		// one more plugin does not push out those users have installed.
		listed := func(e plugin.IndexEntry) bool { return old.ByRepo(e.Repo) != nil }
		big := 0
		for i := range idx.Plugins {
			a, _ := json.Marshal(idx.Plugins[i])
			b, _ := json.Marshal(idx.Plugins[big])
			newer := !listed(idx.Plugins[i]) && listed(idx.Plugins[big])
			if newer || listed(idx.Plugins[i]) == listed(idx.Plugins[big]) && len(a) > len(b) {
				big = i
			}
		}
		e := idx.Plugins[big]
		ix.Log("%s: left out, the index is over %d bytes", e.Repo, maxIndexBytes)
		delete(byID, e.ID)
		idx.Plugins = slices.Delete(idx.Plugins, big, big+1)
	}
	// Icons of plugins no longer listed.
	if names, err := filepath.Glob(filepath.Join(ix.iconDir(), "*.png")); err == nil {
		for _, n := range names {
			if _, ok := byID[strings.TrimSuffix(filepath.Base(n), ".png")]; !ok {
				_ = os.Remove(n)
			}
		}
	}

	// Nothing but the time changed: the index stays as it was.
	idx.GeneratedAt = old.GeneratedAt
	same, err := marshal(idx)
	if err != nil {
		return "", err
	}
	changed := !bytes.Equal(same, oldData)
	if changed {
		idx.GeneratedAt = ix.Now
		data, err := marshal(idx)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(ix.Website, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(ix.indexPath(), data, 0o644); err != nil {
			return "", err
		}
	}
	regData, err := json.MarshalIndent(registry, "", "  ")
	if err != nil {
		return "", err
	}
	regData = append(regData, '\n')
	if prev, _ := os.ReadFile(ix.Registry); !bytes.Equal(prev, regData) {
		if err := os.MkdirAll(filepath.Dir(ix.Registry), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(ix.Registry, regData, 0o644); err != nil {
			return "", err
		}
	}
	state := "unchanged"
	if changed {
		state = "updated"
	}
	if !ix.complete {
		state += "; some repositories could not be read, what the index had of them stays"
	}
	return fmt.Sprintf("%d plugins, %s", len(idx.Plugins), state), nil
}

func marshal(idx *plugin.Index) ([]byte, error) {
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// get asks the API for path and decodes its answer into out.
func (ix *indexer) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ix.API+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if ix.Token != "" {
		req.Header.Set("Authorization", "Bearer "+ix.Token)
	}
	res, err := ix.Client.Do(req)
	if err != nil {
		return transient{err}
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return errNotFound
	case res.StatusCode == http.StatusTooManyRequests, res.StatusCode >= 500,
		res.StatusCode == http.StatusForbidden && (res.Header.Get("X-RateLimit-Remaining") == "0" || res.Header.Get("Retry-After") != ""):
		return transient{fmt.Errorf("GET %s: %s", path, res.Status)}
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("GET %s: %s", path, res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out); err != nil {
		return transient{fmt.Errorf("GET %s: %w", path, err)}
	}
	return nil
}

// search finds the public repositories of the topic, by their names in
// lower case. An error says the list may lack some.
func (ix *indexer) search(ctx context.Context) (map[string]repoInfo, error) {
	found := map[string]repoInfo{}
	for page := 1; page <= 10; page++ {
		var res struct {
			Total      int        `json:"total_count"`
			Incomplete bool       `json:"incomplete_results"`
			Items      []repoInfo `json:"items"`
		}
		q := url.Values{"q": {"topic:" + topic}, "per_page": {"100"}, "page": {fmt.Sprint(page)}, "sort": {"updated"}}
		if err := ix.get(ctx, "/search/repositories?"+q.Encode(), &res); err != nil {
			return found, err
		}
		for _, r := range res.Items {
			if !r.Private {
				found[strings.ToLower(r.FullName)] = r
			}
		}
		if res.Incomplete {
			return found, errors.New("GitHub says the results are incomplete")
		}
		if len(res.Items) < 100 || page*100 >= res.Total {
			return found, nil
		}
	}
	return found, errors.New("more than 1000 repositories")
}

func (ix *indexer) repo(ctx context.Context, repo string) (repoInfo, error) {
	var info repoInfo
	err := ix.get(ctx, "/repos/"+repo, &info)
	return info, err
}

// release downloads and checks the plugin.zip of the latest release of a
// repository, and makes its entry.
func (ix *indexer) release(ctx context.Context, info repoInfo) *result {
	r := &result{info: info}
	repo := info.FullName
	if !plugin.ValidRepo(repo) {
		r.err = fmt.Errorf("the name %q is not owner/repo", repo)
		return r
	}
	var rel struct {
		Tag         string    `json:"tag_name"`
		PublishedAt time.Time `json:"published_at"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		Assets      []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := ix.get(ctx, "/repos/"+repo+"/releases/latest", &rel); err != nil {
		if errors.Is(err, errNotFound) {
			err = errors.New("no release")
		}
		r.err = err
		return r
	}
	version, ok := strings.CutPrefix(rel.Tag, "v")
	if !ok {
		r.err = fmt.Errorf("the tag %q is not v<version>", rel.Tag)
		return r
	}
	if !slices.ContainsFunc(rel.Assets, func(a struct {
		Name string `json:"name"`
	}) bool {
		return a.Name == "plugin.zip"
	}) {
		r.err = fmt.Errorf("the release %s has no plugin.zip", rel.Tag)
		return r
	}
	data, err := ix.download(ctx, ix.GitHub+"/"+repo+"/releases/download/v"+url.PathEscape(version)+"/plugin.zip")
	if err != nil {
		r.err = err
		return r
	}
	pkg, err := plugin.CheckZip(data, "")
	if err != nil {
		r.err = err
		return r
	}
	m := pkg.Manifest
	if m.Version != version {
		r.err = fmt.Errorf("the tag %s is not the version %s of plugin.json", rel.Tag, m.Version)
		return r
	}
	sum := sha256.Sum256(data)
	r.entry = plugin.IndexEntry{
		ID:            m.ID,
		Name:          m.Name,
		Description:   m.Description,
		Kind:          m.Kind,
		Repo:          repo,
		Version:       m.Version,
		PublishedAt:   rel.PublishedAt.UTC(),
		License:       m.License,
		APIVersion:    m.APIVersion,
		MinAppVersion: m.MinAppVersion,
		Capabilities:  rawCapabilities(pkg.Files["plugin.json"]),
		Network:       append([]string{}, m.Network...),
		URL:           plugin.ReleaseURL(repo, m.Version),
		SHA256:        hex.EncodeToString(sum[:]),
		Size:          int64(len(data)),
	}
	if pkg.Icon != nil {
		icon, err := websiteIcon(pkg.Icon)
		if err != nil {
			ix.Log("%s: icon left out: %v", repo, err)
		}
		r.icon = icon
	}
	return r
}

// download downloads a plugin.zip, over HTTPS only.
func (ix *indexer) download(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	c := *ix.Client
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || req.URL.Scheme != "https" {
			return errors.New("bad redirect")
		}
		return nil
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, transient{err}
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		return nil, transient{fmt.Errorf("download: %s", res.Status)}
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("download: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, plugin.MaxZipBytes+1))
	if err != nil {
		return nil, transient{err}
	}
	if len(data) > plugin.MaxZipBytes {
		return nil, fmt.Errorf("plugin.zip is over %d MiB", plugin.MaxZipBytes>>20)
	}
	return data, nil
}

// rawCapabilities copies the capabilities of plugin.json, the strings of
// it.
func rawCapabilities(manifest []byte) []string {
	var m struct {
		Capabilities []any `json:"capabilities"`
	}
	if json.Unmarshal(manifest, &m) != nil {
		return nil
	}
	if len(m.Capabilities) > 32 {
		return nil
	}
	var out []string
	for _, c := range m.Capabilities {
		if s, ok := c.(string); ok && len(s) <= 64 && !slices.Contains(out, s) {
			out = append(out, plugin.CleanText(s, 64))
		}
	}
	return out
}

// websiteIcon checks an icon by what it holds (PNG, JPEG or WebP, at
// most 1 MiB, square, 128 to 4096 a side) and makes the 256×256 PNG the
// website serves of it.
func websiteIcon(data []byte) ([]byte, error) {
	if len(data) > maxIconBytes {
		return nil, fmt.Errorf("over %d KiB", maxIconBytes>>10)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	switch format {
	case "png", "jpeg", "webp":
	default:
		return nil, fmt.Errorf("format %s", format)
	}
	if cfg.Width != cfg.Height || cfg.Width < minIconSide || cfg.Width > maxIconSide {
		return nil, fmt.Errorf("%d×%d is not a square of %d to %d", cfg.Width, cfg.Height, minIconSide, maxIconSide)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	dst := image.NewNRGBA(image.Rect(0, 0, iconSide, iconSide))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, dst); err != nil {
		return nil, err
	}
	if buf.Len() > maxIconPNGBytes {
		return nil, fmt.Errorf("the PNG is over %d KiB", maxIconPNGBytes>>10)
	}
	return buf.Bytes(), nil
}
