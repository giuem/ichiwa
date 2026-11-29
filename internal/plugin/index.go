package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The plugin index, plugins.json (§13): what the index workflow found on
// GitHub, which the app reads to list plugins, check what it installs
// against and learn which are blocked. It is a catalog, not a source of
// trust: what the app downloads it checks itself.

// IndexVersion is the format of the index this host reads.
const IndexVersion = 1

// MaxIndexBytes bounds the index the app reads.
const MaxIndexBytes = 4 << 20

// Index is plugins.json.
type Index struct {
	Version     int          `json:"version"`
	GeneratedAt time.Time    `json:"generatedAt"`
	Blocked     Blocked      `json:"blocked"`
	Plugins     []IndexEntry `json:"plugins"`
}

// Blocked are the plugins taken off the index: by repository and by id.
type Blocked struct {
	Repos []string `json:"repos"`
	IDs   []string `json:"ids"`
}

// IndexEntry is a plugin of the index: its manifest, where it comes from,
// and the plugin.zip of its release.
type IndexEntry struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Description   string    `json:"description,omitempty"`
	Kind          string    `json:"kind"`
	Icon          string    `json:"icon,omitempty"`
	Repo          string    `json:"repo"`
	Version       string    `json:"version"`
	PublishedAt   time.Time `json:"publishedAt"`
	License       string    `json:"license,omitempty"`
	APIVersion    int       `json:"apiVersion"`
	MinAppVersion string    `json:"minAppVersion,omitempty"`
	Capabilities  []string  `json:"capabilities,omitempty"`
	Network       []string  `json:"network"`
	URL           string    `json:"url"`
	SHA256        string    `json:"sha256"`
	Size          int64     `json:"size"`
}

// ErrIndexVersion is an index of a format this host does not know.
var ErrIndexVersion = errors.New("需要更新一集才能读插件列表")

var (
	// repoPattern is a GitHub repository owner/name (§13).
	repoPattern   = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)
	sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ValidRepo tells s is a GitHub repository owner/name.
func ValidRepo(s string) bool {
	if !repoPattern.MatchString(s) {
		return false
	}
	name := s[strings.IndexByte(s, '/')+1:]
	return name != "." && name != ".."
}

// SameRepo tells two repositories are the same: GitHub ignores case.
func SameRepo(a, b string) bool { return strings.EqualFold(a, b) }

// ReleaseURL is where the plugin.zip of the release v<version> of repo is,
// the only URL an index entry may give.
func ReleaseURL(repo, version string) string {
	return "https://github.com/" + repo + "/releases/download/v" + version + "/plugin.zip"
}

// ParseIndex reads plugins.json. An index of a version this host does
// not know is ErrIndexVersion, read no further. Entries that are not
// well formed are left out; fields it does not know are ignored.
func ParseIndex(data []byte) (*Index, error) {
	var head struct {
		Version json.RawMessage `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, fmt.Errorf("插件列表格式错误：%w", err)
	}
	var v int
	if json.Unmarshal(head.Version, &v) != nil || v < 1 {
		return nil, errors.New("插件列表格式错误：没有 version")
	}
	if v != IndexVersion {
		return nil, ErrIndexVersion
	}
	var raw struct {
		GeneratedAt time.Time         `json:"generatedAt"`
		Blocked     json.RawMessage   `json:"blocked"`
		Plugins     []json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("插件列表格式错误：%w", err)
	}
	idx := &Index{Version: v, GeneratedAt: raw.GeneratedAt}
	if err := json.Unmarshal(raw.Blocked, &idx.Blocked); err != nil {
		return nil, errors.New("插件列表格式错误：blocked 不对")
	}
	for i, r := range idx.Blocked.Repos {
		idx.Blocked.Repos[i] = strings.ToLower(r)
	}
	seen := map[string]bool{}
	for _, r := range raw.Plugins {
		var e IndexEntry
		if json.Unmarshal(r, &e) != nil || !e.valid() || seen[e.ID] || seen["repo:"+strings.ToLower(e.Repo)] {
			continue
		}
		seen[e.ID], seen["repo:"+strings.ToLower(e.Repo)] = true, true
		if e.Network == nil {
			e.Network = []string{}
		}
		// Shown as text of a third party (§13).
		e.Name = CleanText(e.Name, maxName)
		e.Description = CleanText(e.Description, maxDescription)
		e.License = CleanText(e.License, maxLicense)
		if len(e.Capabilities) > len(capabilityOrder) {
			e.Capabilities = nil
		}
		idx.Plugins = append(idx.Plugins, e)
	}
	return idx, nil
}

// valid tells the entry has what installing it needs, in the right form.
func (e *IndexEntry) valid() bool {
	return idPattern.MatchString(e.ID) && e.Name != "" && ValidRepo(e.Repo) && len(e.Network) <= maxHosts &&
		len(e.Version) <= maxVersion && semverPattern.MatchString(e.Version) && e.URL == ReleaseURL(e.Repo, e.Version) &&
		sha256Pattern.MatchString(e.SHA256) && e.Size > 0 && e.Size <= MaxZipBytes
}

// Installable tells this host can run the plugin: of a kind and protocol
// version it knows. Others are listed without a way to install them.
func (e *IndexEntry) Installable() bool { return e.Kind == "source" && e.APIVersion == APIVersion }

// Blocks tells the plugin of repo, or of the manifest id, is blocked.
func (idx *Index) Blocks(repo, id string) bool {
	if idx == nil {
		return false
	}
	return slices.Contains(idx.Blocked.Repos, strings.ToLower(repo)) || id != "" && slices.Contains(idx.Blocked.IDs, id)
}

// ByRepo is the entry of repo, nil when it is not listed.
func (idx *Index) ByRepo(repo string) *IndexEntry {
	if idx == nil {
		return nil
	}
	for i := range idx.Plugins {
		if SameRepo(idx.Plugins[i].Repo, repo) {
			return &idx.Plugins[i]
		}
	}
	return nil
}

// ByID is the entry of the plugin id, nil when it is not listed.
func (idx *Index) ByID(id string) *IndexEntry {
	if idx == nil {
		return nil
	}
	for i := range idx.Plugins {
		if idx.Plugins[i].ID == id {
			return &idx.Plugins[i]
		}
	}
	return nil
}

// CompareVersions compares two semantic versions by precedence: -1, 0
// or 1. Build metadata does not count.
func CompareVersions(a, b string) int {
	core := func(v string) (nums []string, pre string) {
		v, _, _ = strings.Cut(v, "+")
		v, pre, _ = strings.Cut(v, "-")
		return strings.Split(v, "."), pre
	}
	an, ap := core(a)
	bn, bp := core(b)
	for i := range 3 {
		var x, y string
		if i < len(an) {
			x = an[i]
		}
		if i < len(bn) {
			y = bn[i]
		}
		if c := compareNumeric(x, y); c != 0 {
			return c
		}
	}
	switch {
	case ap == bp:
		return 0
	case ap == "":
		return 1
	case bp == "":
		return -1
	}
	as, bs := strings.Split(ap, "."), strings.Split(bp, ".")
	for i := range min(len(as), len(bs)) {
		x, y := as[i], bs[i]
		xn, yn := isDigits(x), isDigits(y)
		var c int
		switch {
		case xn && yn:
			c = compareNumeric(x, y)
		case xn:
			c = -1
		case yn:
			c = 1
		default:
			c = strings.Compare(x, y)
		}
		if c != 0 {
			return c
		}
	}
	switch {
	case len(as) < len(bs):
		return -1
	case len(as) > len(bs):
		return 1
	}
	return 0
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// compareNumeric compares numbers written without leading zeros, of any
// length.
func compareNumeric(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// AddedHosts are the permissions of now (Manifest.Permissions) that
// before does not cover: what an update asks the user about (§13). A
// host is covered by itself, by a wildcard above it and by AnyHost; a
// {setting:<key>} only by itself; a host that gets credentials only by
// the same, or a wildcard above it that does.
func AddedHosts(before, now []string) []string {
	var plain, creds []string
	for _, h := range before {
		if c, ok := strings.CutPrefix(h, CredentialPrefix); ok {
			creds = append(creds, c)
		} else {
			plain = append(plain, h)
		}
	}
	var out []string
	for _, h := range now {
		if c, ok := strings.CutPrefix(h, CredentialPrefix); ok {
			if !covered(c, creds, false) {
				out = append(out, h)
			}
		} else if !covered(h, plain, true) {
			out = append(out, h)
		}
	}
	return out
}
