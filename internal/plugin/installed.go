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
	"sync"
	"time"
)

// Installed is a plugin installed from GitHub, as the store keeps it.
type Installed struct {
	ID      string `json:"id"`
	Repo    string `json:"repo"` // bound to the id: updates come from it only
	Version string `json:"version"`
	SHA256  string `json:"sha256"` // of its plugin.zip
	// Network is the hosts the user agreed to, which an update may not
	// add to without asking.
	Network     []string  `json:"network"`
	InstalledAt time.Time `json:"installedAt"`
	UpdatedAt   time.Time `json:"updatedAt,omitzero"`
}

// Store keeps the installed plugins: their packages as downloaded, in
// <dir>/installed/<id>.zip, and what is known of them in
// <dir>/installed.json. Every change is written to a staging file first
// and renamed into place, so a failure leaves what was there. It is safe
// for concurrent use.
type Store struct {
	dir string
	mu  sync.Mutex
	st  storeFile
}

type storeFile struct {
	Plugins []Installed `json:"plugins"`
	// Checked is when updates were last looked for.
	Checked time.Time `json:"checked,omitzero"`
}

// OpenStore opens the store in dir, creating nothing until it changes.
func OpenStore(dir string) *Store {
	s := &Store{dir: dir}
	if data, err := os.ReadFile(s.listPath()); err == nil {
		_ = json.Unmarshal(data, &s.st)
	}
	// Staging files a crash left behind.
	if names, err := filepath.Glob(filepath.Join(dir, "installed", "*.tmp")); err == nil {
		for _, n := range names {
			_ = os.Remove(n)
		}
	}
	return s
}

func (s *Store) listPath() string         { return filepath.Join(s.dir, "installed.json") }
func (s *Store) zipPath(id string) string { return filepath.Join(s.dir, "installed", id+".zip") }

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

// SetChecked notes updates were looked for at t.
func (s *Store) SetChecked(t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.st.Checked
	s.st.Checked = t
	if err := s.saveLocked(); err != nil {
		s.st.Checked = prev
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
	data, err := readFileMax(s.zipPath(id), MaxZipBytes)
	if err != nil {
		return nil, err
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

// Put installs zip as the plugin rec, replacing the version installed
// before only once the new one is written, and putting it back when the
// list cannot be saved. The id stays bound to the repository it was
// first installed from.
func (s *Store) Put(rec Installed, zip []byte) error {
	sum := sha256.Sum256(zip)
	rec.SHA256 = hex.EncodeToString(sum[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.st.Plugins, func(p Installed) bool { return p.ID == rec.ID })
	if i >= 0 && !SameRepo(s.st.Plugins[i].Repo, rec.Repo) {
		return fmt.Errorf("插件 %s 已经从 %s 安装，不能用 %s 的替换", rec.ID, s.st.Plugins[i].Repo, rec.Repo)
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "installed"), 0o700); err != nil {
		return err
	}
	path := s.zipPath(rec.ID)
	tmp := path + ".tmp"
	if err := writeSynced(tmp, zip); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// The version before, to put back.
	var old []byte
	if i >= 0 {
		old, _ = os.ReadFile(path)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	prev := slices.Clone(s.st.Plugins)
	if i >= 0 {
		rec.InstalledAt, rec.UpdatedAt = s.st.Plugins[i].InstalledAt, time.Now().UTC()
		s.st.Plugins[i] = rec
	} else {
		rec.InstalledAt = time.Now().UTC()
		s.st.Plugins = append(s.st.Plugins, rec)
		sort.Slice(s.st.Plugins, func(a, b int) bool { return s.st.Plugins[a].ID < s.st.Plugins[b].ID })
	}
	if err := s.saveLocked(); err != nil {
		s.st.Plugins = prev
		if old != nil {
			_ = writeSynced(tmp, old)
			_ = os.Rename(tmp, path)
		} else {
			_ = os.Remove(path)
		}
		return err
	}
	return nil
}

// Remove uninstalls the plugin id.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.st.Plugins, func(p Installed) bool { return p.ID == id })
	if i < 0 {
		return nil
	}
	prev := slices.Clone(s.st.Plugins)
	s.st.Plugins = slices.Delete(s.st.Plugins, i, i+1)
	if err := s.saveLocked(); err != nil {
		s.st.Plugins = prev
		return err
	}
	_ = os.Remove(s.zipPath(id))
	return nil
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	tmp := s.listPath() + ".tmp"
	if err := writeSynced(tmp, data); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.listPath()); err != nil {
		_ = os.Remove(tmp)
		return err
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
