package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Installed is a plugin installed, as the store keeps it.
type Installed struct {
	ID string `json:"id"`
	// Repo is bound to the id: updates come from it only. It is ""
	// for a plugin installed from this computer, which is bound to
	// none and not looked at for updates.
	Repo string `json:"repo"`
	// Commit is the commit of the source it was installed from, "" for
	// a release: its updates are looked for by commit.
	Commit  string `json:"commit,omitempty"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"` // of its plugin.zip
	// File is the name of its package in the folder of packages.
	File string `json:"file"`
	// Network is what the user agreed to the plugin reaching
	// (Manifest.Permissions), which an update may not add to without
	// asking.
	Network     []string  `json:"network"`
	InstalledAt time.Time `json:"installedAt"`
	UpdatedAt   time.Time `json:"updatedAt,omitzero"`
}

// Local tells the plugin was installed from this computer.
func (r Installed) Local() bool { return r.Repo == "" }

// From is where the plugin comes from, as the user reads it.
func (r Installed) From() string {
	if r.Local() {
		return "来自本机"
	}
	return "来自 " + r.Repo
}

// Store keeps the installed plugins: their packages as downloaded, in
// <dir>/installed/<id>-<digest>.zip, and what is known of them in
// <dir>/installed.json. A package is written under a name of its own,
// and only the rename of installed.json over the old one makes it the
// installed version: a failure or a crash at any point leaves the old
// version whole. It is safe for concurrent use.
type Store struct {
	dir string
	mu  sync.Mutex
	st  storeFile
	// Broken is why installed.json could not be read, "" when it was.
	// The store then changes nothing, on the disk or in memory, until
	// the file reads again, unless it came back from its backup
	// (Restored); no package is ever removed meanwhile.
	Broken   string
	Restored bool
	readOnly bool
}

type storeFile struct {
	Plugins []Installed `json:"plugins"`
	// Checked is when updates were last looked for.
	Checked time.Time `json:"checked,omitzero"`
	// Pending are the versions found that reach new hosts, by id, which
	// wait for the user and are looked for again at the next launch.
	Pending map[string]string `json:"pending,omitempty"`
}

// ErrChanged is an install of a plugin whose installed version changed
// since the install was prepared: uninstalled, or updated meanwhile.
var ErrChanged = errors.New("这个片源刚刚被更新或卸载了，请重新操作")

// ErrStoreBroken is a change refused while installed.json cannot be
// read: it would overwrite what it lists.
var ErrStoreBroken = errors.New("装好的片源列表读不出来，暂时不能安装、更新或卸载")

// OpenStore opens the store in dir, creating nothing until it changes.
// Only when installed.json reads and parses does it clean the packages
// no record names: a list that cannot be read now (a permission, a file
// another program holds, a bad write) must not cost the packages it
// lists. A list that does not parse is replaced by its backup, the copy
// of the last list saved, when that parses; otherwise the store keeps
// both files and changes nothing.
func OpenStore(dir string) *Store {
	s := &Store{dir: dir}
	data, err := os.ReadFile(s.listPath())
	switch {
	case errors.Is(err, os.ErrNotExist):
		// Nothing installed yet, or nothing saved: nothing to clean
		// by.
	case err != nil:
		s.Broken, s.readOnly = err.Error(), true
	default:
		if err := json.Unmarshal(data, &s.st); err != nil {
			s.st = storeFile{}
			s.Broken = err.Error()
			bak, berr := os.ReadFile(s.backupPath())
			if berr == nil && json.Unmarshal(bak, &s.st) == nil {
				s.Restored = true
			} else {
				s.st, s.readOnly = storeFile{}, true
			}
			break
		}
		s.sweep()
	}
	return s
}

// ReadOnly tells the store changes nothing, as installed.json could not
// be read.
func (s *Store) ReadOnly() bool { return s.readOnly }

func (s *Store) backupPath() string { return s.listPath() + ".bak" }

// sweep removes the staging files and the packages no record names,
// which a crash or a failed install left behind.
func (s *Store) sweep() {
	if tops, err := os.ReadDir(s.dir); err == nil {
		for _, e := range tops {
			if isStoreTemp(e.Name()) {
				_ = os.Remove(filepath.Join(s.dir, e.Name()))
			}
		}
	}
	names, err := os.ReadDir(filepath.Join(s.dir, "installed"))
	if err != nil {
		return
	}
	keep := map[string]bool{}
	for _, p := range s.st.Plugins {
		keep[p.File] = true
	}
	for _, e := range names {
		if !keep[e.Name()] {
			_ = os.Remove(filepath.Join(s.dir, "installed", e.Name()))
		}
	}
}

func (s *Store) listPath() string { return filepath.Join(s.dir, "installed.json") }
func (s *Store) zipPath(file string) string {
	return filepath.Join(s.dir, "installed", file)
}

// Path is where the package of the plugin id is, "" when it is not
// installed.
func (s *Store) Path(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.getLocked(id); ok {
		return s.zipPath(rec.File)
	}
	return ""
}

// List returns the installed plugins, by id.
func (s *Store) List() []Installed {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.st.Plugins)
}

// Get returns the installed plugin id.
func (s *Store) Get(id string) (Installed, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(id)
}

func (s *Store) getLocked(id string) (Installed, bool) {
	for _, p := range s.st.Plugins {
		if p.ID == id {
			return p, true
		}
	}
	return Installed{}, false
}

// ByRepo returns the plugin installed from repo.
func (s *Store) ByRepo(repo string) (Installed, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.st.Plugins {
		if SameRepo(p.Repo, repo) {
			return p, true
		}
	}
	return Installed{}, false
}

// Checked is when updates were last looked for.
func (s *Store) Checked() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Checked
}

// Pending are the updates waiting for the user, version by id.
func (s *Store) Pending() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for id, v := range s.st.Pending {
		out[id] = v
	}
	return out
}

// SetChecked notes updates were looked for at t, and the updates that
// wait for the user.
func (s *Store) SetChecked(t time.Time, pending map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.st
	s.st.Checked, s.st.Pending = t, pending
	if err := s.saveLocked(); err != nil {
		s.st = prev
		return err
	}
	return nil
}

// Read reads and checks the package of the installed plugin id, which
// must be the one installed.
func (s *Store) Read(id, appVersion string) (*Package, error) {
	rec, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("插件 %s 没有安装", id)
	}
	data, err := readFileMax(s.zipPath(rec.File), MaxZipBytes)
	if err != nil {
		return nil, errors.New("插件文件不见了，请重新安装")
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != rec.SHA256 {
		return nil, errors.New("插件文件被改动过，请重新安装")
	}
	pkg, err := ReadZip(data, appVersion)
	if err != nil {
		return nil, err
	}
	if pkg.Manifest.ID != id {
		return nil, errors.New("插件文件被改动过，请重新安装")
	}
	return pkg, nil
}

// Put installs zip as the plugin rec, binding its id to rec.Repo.
func (s *Store) Put(rec Installed, zip []byte) error {
	return s.put(rec, zip, false, "")
}

// PutIf installs zip as the plugin rec only while the version installed
// is still was ("" for none): an install prepared before an uninstall or
// another update of the same plugin is ErrChanged, and changes nothing.
func (s *Store) PutIf(rec Installed, zip []byte, was string) error {
	return s.put(rec, zip, true, was)
}

func (s *Store) put(rec Installed, zip []byte, check bool, was string) error {
	sum := sha256.Sum256(zip)
	rec.SHA256 = hex.EncodeToString(sum[:])
	rec.File = rec.ID + "-" + rec.SHA256[:16] + ".zip"
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readOnly {
		return ErrStoreBroken
	}
	old, had := s.getLocked(rec.ID)
	if had && !SameRepo(old.Repo, rec.Repo) {
		return fmt.Errorf("插件 %s 已经从 %s 安装，不能用 %s 的替换", rec.ID, old.Repo, rec.Repo)
	}
	if check && (had != (was != "") || had && old.Version != was) {
		return ErrChanged
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "installed"), 0o700); err != nil {
		return err
	}
	// Always written, though the same version may be there under the
	// same name: a reinstall is how a package changed or lost on the
	// disk is repaired. Renaming over it is atomic as well.
	path := s.zipPath(rec.File)
	same := had && old.File == rec.File
	tmp := path + ".tmp"
	if err := writeSynced(tmp, zip); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	prev := s.st
	s.st.Plugins = slices.Clone(s.st.Plugins)
	now := time.Now().UTC()
	if had {
		rec.InstalledAt, rec.UpdatedAt = old.InstalledAt, now
		for i := range s.st.Plugins {
			if s.st.Plugins[i].ID == rec.ID {
				s.st.Plugins[i] = rec
			}
		}
	} else {
		rec.InstalledAt = now
		s.st.Plugins = append(s.st.Plugins, rec)
		sort.Slice(s.st.Plugins, func(a, b int) bool { return s.st.Plugins[a].ID < s.st.Plugins[b].ID })
	}
	if v, ok := s.st.Pending[rec.ID]; ok && CompareVersions(v, rec.Version) <= 0 {
		s.st.Pending = clonePending(s.st.Pending)
		delete(s.st.Pending, rec.ID)
	}
	if err := s.saveLocked(); err != nil {
		s.st = prev
		if !same {
			_ = os.Remove(path)
		}
		return err
	}
	if had && !same {
		_ = os.Remove(s.zipPath(old.File))
	}
	return nil
}

func clonePending(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Remove uninstalls the plugin id.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, had := s.getLocked(id)
	if !had {
		return nil
	}
	prev := s.st
	s.st.Plugins = slices.DeleteFunc(slices.Clone(s.st.Plugins), func(p Installed) bool { return p.ID == id })
	if _, ok := s.st.Pending[id]; ok {
		s.st.Pending = clonePending(s.st.Pending)
		delete(s.st.Pending, id)
	}
	if err := s.saveLocked(); err != nil {
		s.st = prev
		return err
	}
	_ = os.Remove(s.zipPath(old.File))
	return nil
}

func (s *Store) saveLocked() error {
	if s.readOnly {
		return ErrStoreBroken
	}
	data, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, "installed.json.*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, s.listPath())
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// The backup that stands in for a list that comes to not parse.
	if bak := s.backupPath() + ".tmp"; writeSynced(bak, data) == nil {
		_ = os.Rename(bak, s.backupPath())
	}
	return nil
}

// writeSynced writes data to path and flushes it to the disk, so that a
// rename after it never leaves an empty file.
func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// isStoreTemp tells a file of dir is a staging file of installed.json.
func isStoreTemp(name string) bool {
	return strings.HasPrefix(name, "installed.json.") && strings.HasSuffix(name, ".tmp")
}
