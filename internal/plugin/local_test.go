package plugin

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// manifestOf is the plugin.json of a plugin of id at version reaching
// hosts.
func manifestOf(id, version string, hosts ...string) string {
	net, _ := json.Marshal(hosts)
	return fmt.Sprintf(`{"id":%q,"name":"插件 %s","kind":"source","version":%q,"apiVersion":1,"main":"index.js","license":"MIT","permissions":{"network":%s}}`, id, id, version, net)
}

// pluginFolder writes a plugin folder of id at version reaching hosts.
func pluginFolder(t *testing.T, id, version string, hosts ...string) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"plugin.json": manifestOf(id, version, hosts...), "index.js": stubJS})
	return dir
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInstallFromFolder(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	ctx := context.Background()
	dir := pluginFolder(t, "mine", "1.0.0", "a.example.com")
	writeFiles(t, dir, map[string]string{".git/HEAD": "x", "node_modules/x/index.js": "x", "lib/util.js": "export const x = 1;"})

	// No index read: installing from this computer goes on all the same.
	o, err := in.PrepareLocal(nil, true, dir)
	if err != nil {
		t.Fatal(err)
	}
	if o.Local != dir || o.Repo != "" || o.Listed || o.Stale || o.Installed != "" {
		t.Fatalf("offer = %+v", o)
	}
	if _, ok := o.Package.Files["lib/util.js"]; !ok || o.Package.Files[".git/HEAD"] != nil || o.Package.Files["node_modules/x/index.js"] != nil {
		t.Fatalf("files = %v", o.Package.Files)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	rec, _ := in.Store.Get("mine")
	if !rec.Local() || rec.From() != "来自本机" || rec.Version != "1.0.0" {
		t.Fatalf("record = %+v", rec)
	}
	// A copy: the folder changed or gone, the plugin stays.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Store.Read("mine", ""); err != nil {
		t.Fatalf("read back: %v", err)
	}
	// Not looked at for updates, even with the index.
	if o, err := in.CheckUpdate(ctx, &Index{}, rec); o != nil || err != nil {
		t.Fatalf("update: %+v, %v", o, err)
	}

	// From this computer again: an update, which asks of a new host.
	dir = pluginFolder(t, "mine", "1.1.0", "a.example.com", "b.example.com")
	o, err = in.PrepareLocal(&Index{}, false, dir)
	if err != nil {
		t.Fatal(err)
	}
	if o.Installed != "1.0.0" || o.Reinstall || len(o.Added) != 1 || o.Added[0] != "b.example.com" {
		t.Fatalf("update offer = %+v", o)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	if rec, _ := in.Store.Get("mine"); rec.Version != "1.1.0" || !rec.Local() {
		t.Fatalf("updated = %+v", rec)
	}
	// The same version again is a reinstall.
	if o, err := in.PrepareLocal(nil, false, dir); err != nil || !o.Reinstall {
		t.Fatalf("reinstall: %+v, %v", o, err)
	}

	// A repository's plugin of its id does not install over it; once it
	// is uninstalled it does.
	g.release(t, "owner/mine", "mine", "2.0.0")
	if _, err := in.Prepare(ctx, &Index{}, false, "owner/mine"); err == nil || !strings.Contains(err.Error(), "本机") {
		t.Fatalf("from a repository over it: %v", err)
	}
	if err := in.Store.Remove("mine"); err != nil {
		t.Fatal(err)
	}
	o, err = in.Prepare(ctx, &Index{}, false, "owner/mine")
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	// And then one from this computer does not install over it.
	if _, err := in.PrepareLocal(nil, false, dir); err == nil || err.Error() != "已有同名的插件来自 owner/mine" {
		t.Fatalf("over a repository's: %v", err)
	}
}

func TestInstallFromZip(t *testing.T) {
	in := newInstaller(t, newFakeGitHub(t))
	zip := makeZip(t, zipEntry{name: "plugin.json", body: manifestOf("zipped", "1.0.0")}, zipEntry{name: "index.js", body: stubJS})
	path := filepath.Join(t.TempDir(), "plugin.zip")
	if err := os.WriteFile(path, zip, 0o644); err != nil {
		t.Fatal(err)
	}
	o, err := in.PrepareLocal(&Index{}, true, path)
	if err != nil {
		t.Fatal(err)
	}
	// The zip installs as it is.
	if string(o.Zip) != string(zip) || o.Local != path || !o.Stale {
		t.Fatalf("offer = %+v", o)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	if rec, _ := in.Store.Get("zipped"); !rec.Local() {
		t.Fatalf("record = %+v", rec)
	}
}

func TestInstallFromThisComputerRefuses(t *testing.T) {
	in := newInstaller(t, newFakeGitHub(t))
	dir := pluginFolder(t, "taken", "1.0.0")
	listed := &Index{Plugins: []IndexEntry{entry("owner/taken", "taken", "1.0.0", []byte("zip"))}}
	if _, err := in.PrepareLocal(listed, false, dir); err == nil || err.Error() != "已有同名的插件来自 owner/taken" {
		t.Errorf("an id of the index: %v", err)
	}
	if _, err := in.PrepareLocal(&Index{Blocked: Blocked{IDs: []string{"taken"}}}, false, dir); !errors.Is(err, ErrBlocked) {
		t.Errorf("blocked: %v", err)
	}
	if _, err := in.PrepareLocal(nil, false, pluginFolder(t, "hongguo", "1.0.0")); err == nil || !strings.Contains(err.Error(), "giuem/ichiwa-hongguo") {
		t.Errorf("reserved: %v", err)
	}

	// A symbolic link, to a file outside or inside the folder.
	link := pluginFolder(t, "link", "1.0.0")
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("secret"), 0o600)
	if err := os.Symlink(secret, filepath.Join(link, "data.txt")); err != nil {
		t.Skip(err)
	}
	if _, err := in.PrepareLocal(nil, false, link); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Errorf("symlink: %v", err)
	}
	// Too large, unpacked.
	big := pluginFolder(t, "big", "1.0.0")
	writeFiles(t, big, map[string]string{"a.bin": strings.Repeat("a", MaxUnpackedBytes)})
	if _, err := in.PrepareLocal(nil, false, big); err == nil {
		t.Error("too large")
	}
	// Too large, packed: what does not compress.
	packed := pluginFolder(t, "packed", "1.0.0")
	noise := make([]byte, MaxZipBytes+1<<20)
	rand.Read(noise)
	writeFiles(t, packed, map[string]string{"noise.bin": string(noise)})
	if _, err := in.PrepareLocal(nil, false, packed); err == nil || !strings.Contains(err.Error(), "超过 8 MiB") {
		t.Errorf("packed too large: %v", err)
	}
	// Too many files.
	many := pluginFolder(t, "many", "1.0.0")
	files := map[string]string{}
	for i := range maxFiles {
		files[fmt.Sprintf("f/%d.txt", i)] = "x"
	}
	writeFiles(t, many, files)
	if _, err := in.PrepareLocal(nil, false, many); err == nil || !strings.Contains(err.Error(), "文件太多") {
		t.Errorf("too many files: %v", err)
	}
	// A FIFO, which would block a read.
	fifo := filepath.Join(t.TempDir(), "plugin.zip")
	if err := syscallMkfifo(fifo); err == nil {
		if _, err := in.PrepareLocal(nil, false, fifo); err == nil || !strings.Contains(err.Error(), "不是文件夹或 zip 文件") {
			t.Errorf("fifo: %v", err)
		}
	}
	// No plugin.json, or not a folder or zip.
	if _, err := in.PrepareLocal(nil, false, t.TempDir()); err == nil {
		t.Error("empty folder")
	}
	junk := filepath.Join(t.TempDir(), "x.zip")
	os.WriteFile(junk, []byte("not a zip"), 0o644)
	if _, err := in.PrepareLocal(nil, false, junk); err == nil {
		t.Error("not a zip")
	}
	// Errors name the file, not the whole path, which would crowd out
	// why.
	missing := filepath.Join(t.TempDir(), strings.Repeat("深", 100), "missing.zip")
	if _, err := in.PrepareLocal(nil, false, missing); err == nil || err.Error() != "读不到 missing.zip" {
		t.Errorf("missing: %v", err)
	}
	if list := in.Store.List(); len(list) != 0 {
		t.Errorf("installed: %+v", list)
	}
}

// commit is a commit id made of a digit.
func commit(d byte) string { return strings.Repeat(string(d), 40) }

// source publishes the source of a plugin of id at version as the latest
// commit c of repo, in a folder as GitHub's archives have it.
func (g *fakeGitHub) source(t *testing.T, repo, c, id, version string, extra ...zipEntry) {
	t.Helper()
	g.sourceOf(t, repo, c, manifestOf(id, version), extra...)
}

// sourceOf is source with the manifest man.
func (g *fakeGitHub) sourceOf(t *testing.T, repo, c, man string, extra ...zipEntry) {
	t.Helper()
	top := repo[strings.IndexByte(repo, '/')+1:] + "-" + c + "/"
	entries := []zipEntry{
		{name: top, mode: os.ModeDir | 0o755},
		{name: top + "plugin.json", body: man},
		{name: top + "index.js", body: stubJS},
		{name: top + "README.md", body: "readme"},
		{name: top + ".github/workflows/release.yml", body: "x"},
	}
	for _, e := range extra {
		e.name = top + e.name
		entries = append(entries, e)
	}
	zip := makeZip(t, entries...)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.heads[repo] = c
	g.sources[repo+"@"+c] = zip
}

func TestInstallFromSource(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	ctx := context.Background()
	g.source(t, "owner/src", commit('1'), "src", "0.1.0")

	o, err := in.Prepare(ctx, &Index{}, false, "owner/src")
	if err != nil {
		t.Fatal(err)
	}
	if o.Commit != commit('1') || o.Listed || o.Manifest().Version != "0.1.0" || o.Repo != "owner/src" {
		t.Fatalf("offer = %+v", o)
	}
	// The top folder went, the hidden files with it.
	if _, ok := o.Package.Files["README.md"]; !ok || len(o.Package.Files) != 3 {
		t.Fatalf("files = %v", o.Package.Files)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	rec, _ := in.Store.Get("src")
	if rec.Commit != commit('1') || rec.Repo != "owner/src" {
		t.Fatalf("record = %+v", rec)
	}
	if _, err := in.Store.Read("src", ""); err != nil {
		t.Fatal(err)
	}

	// The same commit, or a new one of the same version: no update.
	if o, err := in.CheckUpdate(ctx, &Index{}, rec); o != nil || err != nil {
		t.Fatalf("same commit: %+v, %v", o, err)
	}
	g.source(t, "owner/src", commit('2'), "src", "0.1.0")
	if o, err := in.CheckUpdate(ctx, &Index{}, rec); o != nil || err != nil {
		t.Fatalf("same version: %+v, %v", o, err)
	}
	// A greater version is one, of its commit.
	g.source(t, "owner/src", commit('3'), "src", "0.2.0")
	o, err = in.CheckUpdate(ctx, &Index{}, rec)
	if err != nil || o == nil || o.Commit != commit('3') || o.Installed != "0.1.0" {
		t.Fatalf("0.2.0: %+v, %v", o, err)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	if rec, _ := in.Store.Get("src"); rec.Commit != commit('3') || rec.Version != "0.2.0" {
		t.Fatalf("updated = %+v", rec)
	}
	// One that reaches a new host is offered for the user to agree to.
	rec, _ = in.Store.Get("src")
	g.sourceOf(t, "owner/src", commit('4'), manifestOf("src", "0.3.0", "new.example.com"))
	o, err = in.CheckUpdate(ctx, &Index{}, rec)
	if err != nil || o == nil || fmt.Sprint(o.Added) != "[new.example.com]" {
		t.Fatalf("0.3.0: %+v, %v", o, err)
	}
	// Blocked, it is not looked at.
	if _, err := in.CheckUpdate(ctx, &Index{Blocked: Blocked{IDs: []string{"src"}}}, rec); !errors.Is(err, ErrBlocked) {
		t.Fatalf("blocked: %v", err)
	}
}

func TestInstallFromSourceWithoutPluginZip(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	// A release, with no plugin.zip.
	g.mu.Lock()
	g.latest["owner/src"] = "1.0.0"
	g.mu.Unlock()
	g.source(t, "owner/src", commit('a'), "src", "1.0.0")
	o, err := in.Prepare(context.Background(), &Index{}, false, "owner/src")
	if err != nil || o.Commit != commit('a') {
		t.Fatalf("offer = %+v, %v", o, err)
	}
}

func TestInstallFromSourceRefuses(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	ctx := context.Background()
	cases := map[string]struct {
		set  func()
		want string
	}{
		"no plugin.json at the root": {want: "仓库根目录没有 plugin.json", set: func() {
			top := "x-" + commit('1') + "/"
			zip := makeZip(t, zipEntry{name: top + "sub/plugin.json", body: manifestOf("x", "1.0.0")}, zipEntry{name: top + "sub/index.js", body: stubJS})
			g.mu.Lock()
			g.heads["owner/x"], g.sources["owner/x@"+commit('1')] = commit('1'), zip
			g.mu.Unlock()
		}},
		"two top folders": {want: "源码包的格式不对", set: func() {
			zip := makeZip(t, zipEntry{name: "a/plugin.json", body: manifestOf("x", "1.0.0")}, zipEntry{name: "b/index.js", body: stubJS})
			g.mu.Lock()
			g.heads["owner/x"], g.sources["owner/x@"+commit('2')] = commit('2'), zip
			g.mu.Unlock()
		}},
		"a top folder of ..": {want: "源码包的格式不对", set: func() {
			zip := makeZip(t, zipEntry{name: "../plugin.json", body: manifestOf("x", "1.0.0")}, zipEntry{name: "../index.js", body: stubJS})
			g.mu.Lock()
			g.heads["owner/x"], g.sources["owner/x@"+commit('6')] = commit('6'), zip
			g.mu.Unlock()
		}},
		"a path that leaves it, though left out": {want: `".."`, set: func() {
			g.source(t, "owner/x", commit('7'), "x", "1.0.0", zipEntry{name: ".hidden/../../x", body: "x"})
		}},
		"names that differ in case only": {want: "只差大小写", set: func() {
			g.source(t, "owner/x", commit('8'), "x", "1.0.0", zipEntry{name: "Index.js", body: stubJS})
		}},
		"a symbolic link": {want: "符号链接", set: func() {
			g.source(t, "owner/x", commit('3'), "x", "1.0.0", zipEntry{name: "l", body: "/etc/passwd", mode: os.ModeSymlink | 0o777})
		}},
		"an id of the index from another repository": {want: "owner/taken", set: func() {
			g.source(t, "owner/x", commit('4'), "taken", "1.0.0")
		}},
		"a blocked id": {want: ErrBlocked.Error(), set: func() {
			g.source(t, "owner/x", commit('5'), "evil", "1.0.0")
		}},
	}
	idx := &Index{Blocked: Blocked{IDs: []string{"evil"}}, Plugins: []IndexEntry{entry("owner/taken", "taken", "1.0.0", []byte("zip"))}}
	for name, c := range cases {
		c.set()
		if _, err := in.Prepare(ctx, idx, false, "owner/x"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// No such repository.
	if _, err := in.Prepare(ctx, idx, false, "owner/none"); err == nil || !strings.Contains(err.Error(), "找不到这个仓库") {
		t.Errorf("no repository: %v", err)
	}
	// A repository renamed: not taken for one with no release, though
	// its old name has a source.
	g.source(t, "owner/old", commit('9'), "moved", "1.0.0")
	g.mu.Lock()
	g.moved["owner/old"] = "owner/new"
	g.mu.Unlock()
	if _, err := in.Prepare(ctx, idx, false, "owner/old"); err == nil || !strings.Contains(err.Error(), "改名或转移") {
		t.Errorf("renamed: %v", err)
	}
	if len(in.Store.List()) != 0 {
		t.Error("installed")
	}
}

// An update of a plugin installed from a release whose latest release
// has no plugin.zip is an error: it does not turn to the source, which
// could install any version with no question asked.
func TestUpdateOfAReleaseDoesNotTurnToTheSource(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	ctx := context.Background()
	g.release(t, "owner/p", "p", "1.0.0")
	o, err := in.Prepare(ctx, &Index{}, false, "owner/p")
	if err != nil || o.Commit != "" {
		t.Fatalf("offer %+v, %v", o, err)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	rec, _ := in.Store.Get("p")
	g.mu.Lock()
	g.latest["owner/p"] = "2.0.0" // with no plugin.zip
	g.mu.Unlock()
	for _, v := range []string{"0.5.0", "1.0.0", "9.0.0"} {
		g.source(t, "owner/p", commit(v[0]), "p", v)
		if o, err := in.CheckUpdate(ctx, &Index{}, rec); o != nil || err == nil || !strings.Contains(err.Error(), "没有 plugin.zip") {
			t.Errorf("source at %s: %+v, %v", v, o, err)
		}
	}
	if rec, _ := in.Store.Get("p"); rec.Version != "1.0.0" || rec.Commit != "" {
		t.Fatalf("record = %+v", rec)
	}
}

// A plugin installed from source whose repository moved: its feed of
// commits redirects to the new name, which is not taken for it, though
// the old name's archive still downloads.
func TestUpdateFromSourceOfAMovedRepository(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	ctx := context.Background()
	g.source(t, "owner/old", commit('1'), "src", "1.0.0")
	o, err := in.Prepare(ctx, &Index{}, false, "owner/old")
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	rec, _ := in.Store.Get("src")
	g.source(t, "owner/new", commit('2'), "src", "2.0.0")
	g.mu.Lock()
	g.moved["owner/old"] = "owner/new"
	g.sources["owner/old@"+commit('2')] = g.sources["owner/new@"+commit('2')]
	g.mu.Unlock()
	// Blocked under its new name, and not under its old.
	idx := &Index{Blocked: Blocked{Repos: []string{"owner/new"}}}
	o, err = in.CheckUpdate(ctx, idx, rec)
	if o != nil || err == nil || !strings.Contains(err.Error(), "先卸载这个片源，再用仓库的新名字安装") {
		t.Fatalf("moved: %+v, %v", o, err)
	}
	if rec, _ := in.Store.Get("src"); rec.Version != "1.0.0" {
		t.Fatalf("record = %+v", rec)
	}
	// A first install of the old name is told to use the new.
	if err := in.Store.Remove("src"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Prepare(ctx, idx, false, "owner/old"); !errors.Is(err, ErrMoved) {
		t.Fatalf("install: %v", err)
	}
}

// An update of a plugin from a release whose repository moved says what
// to do.
func TestUpdateOfAMovedRelease(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	ctx := context.Background()
	g.release(t, "owner/old", "p", "1.0.0")
	o, err := in.Prepare(ctx, &Index{}, false, "owner/old")
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	rec, _ := in.Store.Get("p")
	g.release(t, "owner/new", "p", "2.0.0")
	g.mu.Lock()
	g.moved["owner/old"] = "owner/new"
	g.mu.Unlock()
	if o, err := in.CheckUpdate(ctx, &Index{}, rec); o != nil || err == nil || !strings.Contains(err.Error(), "先卸载这个片源") {
		t.Fatalf("moved: %+v, %v", o, err)
	}
}

// Installing again a plugin installed from a release, as when it does
// not load, takes a release only: not the source of a repository whose
// latest release has no plugin.zip, nor of one with no release left.
func TestReinstallOfAReleaseDoesNotTurnToTheSource(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	ctx := context.Background()
	g.release(t, "owner/p", "p", "1.0.0")
	o, err := in.Prepare(ctx, &Index{}, false, "owner/p")
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	g.source(t, "owner/p", commit('1'), "p", "1.0.0")
	g.mu.Lock()
	g.latest["owner/p"] = "2.0.0" // with no plugin.zip
	g.mu.Unlock()
	if o, err := in.Prepare(ctx, &Index{}, false, "owner/p"); o != nil || err == nil || !strings.Contains(err.Error(), "没有 plugin.zip") {
		t.Fatalf("no plugin.zip: %+v, %v", o, err)
	}
	g.mu.Lock()
	delete(g.latest, "owner/p")
	g.mu.Unlock()
	if o, err := in.Prepare(ctx, &Index{}, false, "owner/p"); o != nil || !errors.Is(err, errNoRelease) {
		t.Fatalf("no release: %+v, %v", o, err)
	}
	// One installed from source reinstalls from source.
	if err := in.Store.Remove("p"); err != nil {
		t.Fatal(err)
	}
	o, err = in.Prepare(ctx, &Index{}, false, "owner/p")
	if err != nil || o.Commit == "" {
		t.Fatalf("from source: %+v, %v", o, err)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	if o, err := in.Prepare(ctx, &Index{}, false, "owner/p"); err != nil || o.Commit == "" || !o.Reinstall {
		t.Fatalf("again from source: %+v, %v", o, err)
	}
}

// What a source archive leaves out is held only to not leaving it: a
// colon in a file of .github does not refuse the plugin.
func TestSourceLeavesOutWhatPackDoes(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	g.source(t, "owner/src", commit('1'), "src", "1.0.0",
		zipEntry{name: ".github/ISSUE_TEMPLATE/bug:report.md", body: "x"},
		zipEntry{name: "node_modules/a b/c:d.js", body: "x"})
	o, err := in.Prepare(context.Background(), &Index{}, false, "owner/src")
	if err != nil {
		t.Fatal(err)
	}
	for name := range o.Package.Files {
		if strings.HasPrefix(name, ".github") || strings.HasPrefix(name, "node_modules") {
			t.Errorf("%s kept", name)
		}
	}
}

// A plugin written in TypeScript installs from a folder, from a zip file
// and from a repository's source as it is, with no build.
func TestInstallTypeScript(t *testing.T) {
	g := newFakeGitHub(t)
	in := newInstaller(t, g)
	o, err := in.PrepareLocal(nil, false, "testdata/typescript")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(o.Manifest().Main, ".ts") {
		t.Fatalf("main = %s", o.Manifest().Main)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Store.Read(o.Manifest().ID, ""); err != nil {
		t.Fatal(err)
	}

	// The same files packed, from a zip file.
	pkg, err := ReadDir("testdata/typescript", "")
	if err != nil {
		t.Fatal(err)
	}
	packed, err := Pack("testdata/typescript", "")
	if err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "plugin.zip")
	if err := os.WriteFile(zipPath, packed, 0o644); err != nil {
		t.Fatal(err)
	}
	o, err = in.PrepareLocal(nil, false, zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(o.Manifest().Main, ".ts") || !o.Reinstall {
		t.Fatalf("zip offer = %+v", o)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}

	// The same files as a repository's source.
	top := "ts-" + commit('1') + "/"
	var entries []zipEntry
	for name, data := range pkg.Files {
		entries = append(entries, zipEntry{name: top + name, body: string(data)})
	}
	g.mu.Lock()
	g.heads["owner/ts"], g.sources["owner/ts@"+commit('1')] = commit('1'), makeZip(t, entries...)
	g.mu.Unlock()
	in = newInstaller(t, g)
	o, err = in.Prepare(context.Background(), &Index{}, false, "owner/ts")
	if err != nil {
		t.Fatal(err)
	}
	if o.Commit != commit('1') || !strings.HasSuffix(o.Manifest().Main, ".ts") {
		t.Fatalf("offer = %+v", o)
	}
	if err := in.Install(o); err != nil {
		t.Fatal(err)
	}
}
