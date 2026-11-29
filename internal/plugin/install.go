package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/giuem/ichiwa/internal/netguard"
)

// Installing and updating (§13): a plugin.zip is downloaded, checked as
// a whole (its digest against the index, its manifest, its files, its
// exports) without running any of it, and only then offered to the user
// or, for an update that reaches no new host, installed.

// Errors an install tells the user about.
var (
	ErrBlocked     = errors.New("这个插件已被移出插件列表，不能安装")
	ErrMismatch    = errors.New("插件包和列表里的不一致，稍后再试")
	ErrNoIndex     = errors.New("暂时读不到插件列表，稍后再试")
	ErrBadRepo     = errors.New("仓库要写成 owner/repo，比如 giuem/ichiwa-hongguo")
	ErrNotRunnable = errors.New("需要更新一集才能安装这个插件")
)

// ReservedIDs are ids bound to their repository by the app itself, as
// the index's registry binds them (§13), so that they stay bound when
// the index lacks them or cannot be read: the records of the versions
// with Hongguo built in are of its id.
var ReservedIDs = map[string]string{"hongguo": "giuem/ichiwa-hongguo"}

// checkReserved refuses a reserved id from another repository.
func checkReserved(id, repo string) error {
	if owner, ok := ReservedIDs[id]; ok && !SameRepo(owner, repo) {
		return fmt.Errorf("id 为 %s 的插件只能来自 %s，不能安装 %s 的", id, owner, repo)
	}
	return nil
}

// RiskNote is what the user is told before installing a plugin (§11).
const RiskNote = "插件能把你搜的词和在看的内容发给它要访问的网站，可能返回误导性的内容，也会消耗流量。它看不到你的观看记录、电脑上的文件和其他插件的数据。只装信得过的插件。"

// Offer is a plugin downloaded and checked, ready to install once the
// user agrees, or an update of one installed.
type Offer struct {
	// Repo is where it comes from, "" when from this computer: from
	// the folder or zip file at Local.
	Repo    string
	Local   string
	Package *Package
	Zip     []byte
	SHA256  string
	// Listed tells the plugin is in the index, which it was checked
	// against.
	Listed bool
	// Commit is the commit of the source it was made of, "" when it is
	// of a release.
	Commit string
	// Stale tells the index checked against is not the latest.
	Stale bool
	// Installed is the version installed now, "" for a new install;
	// Added the hosts the update reaches that the installed version
	// does not. Reinstall tells the version installed is this one,
	// which does not load.
	Installed string
	Added     []string
	Reinstall bool
}

// Blocked tells idx blocks the plugin offered, by its repository or its
// id.
func (o *Offer) Blocked(idx *Index) bool { return idx.Blocks(o.Repo, o.Manifest().ID) }

// Refused is why idx, read again since the plugin was offered, refuses
// it: its repository or id blocked, or, for a plugin from this computer,
// its id now of a repository's plugin. nil when it does not.
func (o *Offer) Refused(idx *Index) error {
	if o.Blocked(idx) {
		return ErrBlocked
	}
	if e := idx.ByID(o.Manifest().ID); o.Local != "" && e != nil {
		return sameName(e.Repo)
	}
	return nil
}

// Manifest is the offered plugin's manifest.
func (o *Offer) Manifest() *Manifest { return o.Package.Manifest }

// Record is what the store keeps of the plugin once installed.
func (o *Offer) Record() Installed {
	m := o.Manifest()
	return Installed{ID: m.ID, Repo: o.Repo, Commit: o.Commit, Version: m.Version, SHA256: o.SHA256, Network: m.Permissions()}
}

// Installer downloads and checks plugins for installing and updating.
type Installer struct {
	Fetcher    *Fetcher
	Store      *Store
	AppVersion string
}

// Prepare downloads and checks the plugin of repo for installing, against
// idx (stale when it is not the latest read): the version idx lists, or
// the latest release when it lists none. idx nil refuses: without it
// neither what is blocked nor the digest can be checked.
func (in *Installer) Prepare(ctx context.Context, idx *Index, stale bool, repo string) (*Offer, error) {
	if !ValidRepo(repo) {
		return nil, ErrBadRepo
	}
	if idx == nil {
		return nil, ErrNoIndex
	}
	if idx.Blocks(repo, "") {
		return nil, ErrBlocked
	}
	if rec, ok := in.Store.ByRepo(repo); ok {
		repo = rec.Repo // as it was installed
	}
	var o *Offer
	var err error
	if e := idx.ByRepo(repo); e != nil {
		if !e.Installable() {
			return nil, ErrNotRunnable
		}
		o, err = in.fromIndex(ctx, e)
	} else {
		// A plugin installed from a release installs from a release
		// again, as its updates do.
		rec, had := in.Store.ByRepo(repo)
		o, err = in.fromRelease(ctx, idx, repo, "", !had || rec.Commit != "")
	}
	if err != nil {
		return nil, err
	}
	if o.Blocked(idx) {
		return nil, ErrBlocked
	}
	if err := checkReserved(o.Manifest().ID, o.Repo); err != nil {
		return nil, err
	}
	o.Stale = stale
	if rec, ok := in.Store.Get(o.Manifest().ID); ok {
		if rec.Local() {
			return nil, fmt.Errorf("已经从本机装了 id 为 %s 的插件，卸载后才能装 %s 的", rec.ID, o.Repo)
		}
		if !SameRepo(rec.Repo, o.Repo) {
			return nil, fmt.Errorf("已经从 %s 装了 id 为 %s 的插件，不能再装 %s 的", rec.Repo, rec.ID, o.Repo)
		}
		o.Installed = rec.Version
		o.Reinstall = rec.Version == o.Manifest().Version
		o.Added = AddedHosts(rec.Network, o.Manifest().Permissions())
	}
	return o, nil
}

// fromIndex downloads the version e lists and checks it is that one.
func (in *Installer) fromIndex(ctx context.Context, e *IndexEntry) (*Offer, error) {
	data, err := in.Fetcher.Download(ctx, in.Fetcher.ReleaseURL(e.Repo, e.Version))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != e.SHA256 || int64(len(data)) != e.Size {
		return nil, ErrMismatch
	}
	pkg, err := in.check(data)
	if err != nil {
		return nil, err
	}
	if pkg.Manifest.ID != e.ID || pkg.Manifest.Version != e.Version {
		return nil, ErrMismatch
	}
	return &Offer{Repo: e.Repo, Package: pkg, Zip: data, SHA256: e.SHA256, Listed: true}, nil
}

// fromRelease downloads the plugin of a repository the index does not
// list: of its latest release, or of version when it is not "". Its id
// may be neither blocked nor another repository's. A repository with no
// release, or none with a plugin.zip, installs from source when source
// says so.
func (in *Installer) fromRelease(ctx context.Context, idx *Index, repo, version string, source bool) (*Offer, error) {
	if version == "" {
		var err error
		version, err = in.Fetcher.LatestVersion(ctx, repo)
		if errors.Is(err, errNoRelease) && source {
			return in.fromSource(ctx, idx, repo, "")
		}
		if err != nil {
			return nil, err
		}
	}
	data, err := in.Fetcher.Download(ctx, in.Fetcher.ReleaseURL(repo, version))
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) && se.Code == 404 {
			if source {
				return in.fromSource(ctx, idx, repo, "")
			}
			return nil, errors.New("这个仓库的最新发布里没有 plugin.zip")
		}
		return nil, err
	}
	pkg, err := in.check(data)
	if err != nil {
		return nil, err
	}
	m := pkg.Manifest
	if m.Version != version {
		return nil, fmt.Errorf("发布的标签 v%s 和插件的版本 %s 不一致", version, m.Version)
	}
	if idx.Blocks(repo, m.ID) {
		return nil, ErrBlocked
	}
	if e := idx.ByID(m.ID); e != nil && !SameRepo(e.Repo, repo) {
		return nil, fmt.Errorf("插件列表里 id 为 %s 的插件来自 %s，不能安装 %s 的", m.ID, e.Repo, repo)
	}
	sum := sha256.Sum256(data)
	return &Offer{Repo: repo, Package: pkg, Zip: data, SHA256: hex.EncodeToString(sum[:])}, nil
}

// check reads and compiles a package without running it.
func (in *Installer) check(data []byte) (*Package, error) {
	return CheckZip(data, in.AppVersion)
}

// CheckUpdate looks for a newer version of the installed plugin rec: the
// one idx lists, or the latest release of a plugin it does not list, or,
// for one installed from source, the source of a newer commit whose
// manifest has a greater version. It returns nil when there is none,
// and for a plugin installed from this computer. A blocked plugin is
// ErrBlocked, and is not updated.
func (in *Installer) CheckUpdate(ctx context.Context, idx *Index, rec Installed) (*Offer, error) {
	if rec.Local() {
		return nil, nil
	}
	if idx == nil {
		return nil, ErrNoIndex
	}
	if idx.Blocks(rec.Repo, rec.ID) {
		return nil, ErrBlocked
	}
	var o *Offer
	var err error
	if e := idx.ByRepo(rec.Repo); e != nil {
		if e.ID != rec.ID {
			return nil, fmt.Errorf("插件列表里 %s 的插件 id 变成了 %s", rec.Repo, e.ID)
		}
		if CompareVersions(e.Version, rec.Version) <= 0 {
			return nil, nil
		}
		if !e.Installable() {
			return nil, ErrNotRunnable
		}
		o, err = in.fromIndex(ctx, e)
		if err == nil {
			o.Listed = true
		}
	} else if rec.Commit != "" {
		o, err = in.fromSource(ctx, idx, rec.Repo, rec.Commit)
		if err == nil && (o == nil || CompareVersions(o.Manifest().Version, rec.Version) <= 0) {
			return nil, nil
		}
	} else {
		var latest string
		latest, err = in.Fetcher.LatestVersion(ctx, rec.Repo)
		if err == nil {
			if CompareVersions(latest, rec.Version) <= 0 {
				return nil, nil
			}
			o, err = in.fromRelease(ctx, idx, rec.Repo, latest, false)
		}
	}
	if errors.Is(err, ErrMoved) {
		return nil, errors.New("这个仓库改名或转移了：先卸载这个片源，再用仓库的新名字安装")
	}
	if err != nil {
		return nil, err
	}
	if o.Manifest().ID != rec.ID {
		return nil, fmt.Errorf("新版本的插件 id 变成了 %s", o.Manifest().ID)
	}
	if o.Blocked(idx) {
		return nil, ErrBlocked
	}
	if err := checkReserved(rec.ID, rec.Repo); err != nil {
		return nil, err
	}
	o.Repo = rec.Repo
	o.Installed = rec.Version
	o.Added = AddedHosts(rec.Network, o.Manifest().Permissions())
	return o, nil
}

// Install installs the plugin offered, only while the version it was
// offered against is still the one installed (ErrChanged otherwise).
func (in *Installer) Install(o *Offer) error {
	return in.Store.PutIf(o.Record(), o.Zip, o.Installed)
}

// PermissionLabel is how an entry of Manifest.Permissions shows to the
// user, with m the manifest it is of, for the label of a setting.
func PermissionLabel(e string, m *Manifest) string {
	if h, ok := strings.CutPrefix(e, CredentialPrefix); ok {
		return PermissionLabel(h, m) + "（带登录信息）"
	}
	if e == netguard.AnyHost {
		return "任何网站"
	}
	if key, ok := netguard.SettingKey(e); ok {
		if s, ok := m.SettingByKey(key); ok {
			return "你在设置里填的服务器（" + s.Label + "）"
		}
		return "你在设置里填的服务器"
	}
	return e
}

// Notes for the install of a plugin that reaches any host, or the user's
// server (§11), told besides RiskNote.
const (
	AnyHostNote    = "它可以访问任何网站。"
	UserServerNote = "它会访问你在设置里填的服务器，可以是局域网里的。"
)
