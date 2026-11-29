package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Installing from this computer (§13): a plugin folder or a plugin.zip
// the user picks is checked as a download is, and copied into the store,
// bound to no repository. It is not looked at for updates; installing it
// from this computer again updates it.

// PrepareLocal reads and checks the plugin of the folder or zip file at
// path for installing, against idx, which may be nil when no index could
// be read (stale when it is not the latest). A folder is packed as
// ichiwa-plugin pack packs it, within the same limits as a zip.
func (in *Installer) PrepareLocal(idx *Index, stale bool, path string) (*Offer, error) {
	data, err := readLocal(path)
	if err != nil {
		return nil, err
	}
	pkg, err := in.check(data)
	if err != nil {
		return nil, err
	}
	m := pkg.Manifest
	if idx.Blocks("", m.ID) {
		return nil, ErrBlocked
	}
	if e := idx.ByID(m.ID); e != nil {
		return nil, sameName(e.Repo)
	}
	if repo, ok := ReservedIDs[m.ID]; ok {
		return nil, sameName(repo)
	}
	sum := sha256.Sum256(data)
	o := &Offer{Package: pkg, Zip: data, SHA256: hex.EncodeToString(sum[:]), Local: path, Stale: stale && idx != nil}
	if rec, ok := in.Store.Get(m.ID); ok {
		if !rec.Local() {
			return nil, sameName(rec.Repo)
		}
		o.Installed = rec.Version
		o.Reinstall = rec.Version == m.Version
		o.Added = AddedHosts(rec.Network, m.Permissions())
	}
	return o, nil
}

// sameName refuses a plugin from this computer whose id is of a plugin
// from repo.
func sameName(repo string) error { return fmt.Errorf("已有同名的插件来自 %s", repo) }

// readLocal reads the zip file at path, or packs the folder at path.
// Its errors name the file, not its path, which would crowd out why.
func readLocal(path string) ([]byte, error) {
	name := filepath.Base(path)
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("读不到 %s", name)
	}
	if !info.IsDir() {
		// Nor a FIFO, which would block the read, nor a device.
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s 不是文件夹或 zip 文件", name)
		}
		if info.Size() > MaxZipBytes {
			return nil, fmt.Errorf("插件包超过 %d MiB", MaxZipBytes>>20)
		}
		data, err := readFileMax(path, MaxZipBytes)
		if err != nil {
			return nil, fmt.Errorf("读不到 %s", name)
		}
		return data, nil
	}
	// ReadDir refuses symbolic links and paths that leave the folder,
	// and bounds the files as a zip's. What goes wrong in it is of a
	// path inside the folder, but for the folder itself.
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, fmt.Errorf("读不到 %s", name)
	}
	root.Close()
	pkg, err := ReadDir(path, "")
	if err != nil {
		return nil, err
	}
	return packFiles(pkg.Files)
}

// packFiles zips the files of a package, which must fit a plugin.zip.
func packFiles(files map[string][]byte) ([]byte, error) {
	data, err := zipFiles(files, zip.Deflate)
	if err != nil {
		return nil, err
	}
	if len(data) > MaxZipBytes {
		return nil, fmt.Errorf("打出的包超过 %d MiB", MaxZipBytes>>20)
	}
	return data, nil
}

// Installing from source (§13): a repository the index does not list,
// with no release or no plugin.zip in its latest, installs from the
// source archive of the latest commit of its default branch, whose
// version is its manifest's. Its updates are looked for by commit.

// errNoRelease is a repository with no release, or whose latest release
// has no plugin.zip: what installs from source.
var errNoRelease = errors.New("这个仓库还没有发布插件")

// fromSource downloads the source of the latest commit of repo, unless
// it is the commit since (then nil, nil).
func (in *Installer) fromSource(ctx context.Context, idx *Index, repo, since string) (*Offer, error) {
	commit, err := in.Fetcher.HeadCommit(ctx, repo)
	if err != nil {
		return nil, err
	}
	if commit == since {
		return nil, nil
	}
	archive, err := in.Fetcher.Download(ctx, in.Fetcher.SourceURL(repo, commit))
	if err != nil {
		return nil, err
	}
	data, err := unwrapSource(archive)
	if err != nil {
		return nil, err
	}
	pkg, err := in.check(data)
	if err != nil {
		return nil, err
	}
	m := pkg.Manifest
	if idx.Blocks(repo, m.ID) {
		return nil, ErrBlocked
	}
	if e := idx.ByID(m.ID); e != nil && !SameRepo(e.Repo, repo) {
		return nil, fmt.Errorf("插件列表里 id 为 %s 的插件来自 %s，不能安装 %s 的", m.ID, e.Repo, repo)
	}
	sum := sha256.Sum256(data)
	return &Offer{Repo: repo, Package: pkg, Zip: data, SHA256: hex.EncodeToString(sum[:]), Commit: commit}, nil
}

// unwrapSource makes a plugin.zip of a GitHub source archive: its files
// are in one folder, <repo>-<commit>/, which goes. Hidden files and
// node_modules are left out, as pack leaves them; a symbolic link is
// refused, as in a plugin.zip.
func unwrapSource(archive []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("源码包不是有效的 zip：%w", err)
	}
	out := newFiles()
	top := ""
	for _, zf := range zr.File {
		dir, rest, ok := strings.Cut(zf.Name, "/")
		if top == "" {
			top = dir
		}
		if !ok || dir != top || checkPath(top) != nil {
			return nil, errors.New("源码包的格式不对")
		}
		if rest == "" {
			continue
		}
		// What is left out may not leave the archive either, but is
		// not held to the rest of checkPath: a colon in a file of
		// .github does not make the plugin.
		name := strings.TrimSuffix(rest, "/")
		if skipped(name) {
			if leaves(name) {
				return nil, fmt.Errorf("路径 %q 含有 \"..\"", name)
			}
			continue
		}
		if err := checkPath(name); err != nil {
			return nil, err
		}
		if strings.HasSuffix(rest, "/") && zf.Mode().IsDir() {
			continue
		}
		if zf.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("插件不能含符号链接：%s", rest)
		}
		if !zf.Mode().IsRegular() {
			return nil, fmt.Errorf("插件含有不是普通文件的 %s", rest)
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, fmt.Errorf("读取 %s：%w", rest, err)
		}
		err = out.add(rest, rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
	}
	if _, ok := out.m["plugin.json"]; !ok {
		return nil, errors.New("仓库根目录没有 plugin.json")
	}
	return packFiles(out.m)
}

// leaves tells the path p could lead out of where it is: absolute, or
// with a backslash or a "..".
func leaves(p string) bool {
	if strings.HasPrefix(p, "/") || strings.Contains(p, `\`) {
		return true
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// skipped tells a path of a folder lies in what pack leaves out.
func skipped(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if skipEntry(seg) {
			return true
		}
	}
	return false
}
