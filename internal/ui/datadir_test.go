package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The data kept under the Chinese name moves to Ichiwa, which is made.
func TestDataMovesToIchiwa(t *testing.T) {
	base := t.TempDir()
	writeFiles(t, filepath.Join(base, "一集"), map[string]string{
		"library.db": "db", "library.db-wal": "wal", "plugins/installed.json": "[]",
	})
	dir, left, err := settleDataDir(base)
	if err != nil || left != "" || dir != filepath.Join(base, "Ichiwa") {
		t.Fatalf("dir %q, left %q, %v", dir, left, err)
	}
	if readFile(t, filepath.Join(dir, "library.db-wal")) != "wal" || readFile(t, filepath.Join(dir, "plugins", "installed.json")) != "[]" {
		t.Fatal("not moved")
	}
	if _, err := os.Lstat(filepath.Join(base, "一集")); !os.IsNotExist(err) {
		t.Fatalf("the old folder stays: %v", err)
	}
}

// An Ichiwa folder without data, as one of the window's place, takes the
// data; what it has stays, but for the database.
func TestDataMovesIntoAFolderWithoutData(t *testing.T) {
	base := t.TempDir()
	writeFiles(t, filepath.Join(base, "一集"), map[string]string{
		"library.db": "db", "window-state.json": "old", "plugins/installed.json": "[]",
	})
	writeFiles(t, filepath.Join(base, "Ichiwa"), map[string]string{
		"window-state.json": "new", "library.db-wal": "stray",
	})
	dir, left, err := settleDataDir(base)
	if err != nil || left != "" {
		t.Fatalf("left %q, %v", left, err)
	}
	if readFile(t, filepath.Join(dir, "library.db")) != "db" || readFile(t, filepath.Join(dir, "window-state.json")) != "new" {
		t.Fatal("not moved")
	}
	if _, err := os.Lstat(filepath.Join(dir, "plugins", "installed.json")); err != nil {
		t.Fatal(err)
	}
	// The window's place there stays behind; nothing to move again.
	if hasData(filepath.Join(base, "一集")) {
		t.Fatal("data left")
	}
}

// Data in both is not overwritten: the old folder is told of, until the
// user asks not to be told again.
func TestDataInBothStays(t *testing.T) {
	base := t.TempDir()
	writeFiles(t, filepath.Join(base, "一集"), map[string]string{"library.db": "zh"})
	writeFiles(t, filepath.Join(base, "Ichiwa"), map[string]string{"library.db": "en"})
	dir, left, err := settleDataDir(base)
	if err != nil || left != filepath.Join(base, "一集") {
		t.Fatalf("left %q, %v", left, err)
	}
	if readFile(t, filepath.Join(dir, "library.db")) != "en" || readFile(t, filepath.Join(left, "library.db")) != "zh" {
		t.Fatal("overwritten")
	}
	writeFiles(t, left, map[string]string{leftMark: ""})
	if _, left, err := settleDataDir(base); err != nil || left != "" {
		t.Fatalf("left %q, %v", left, err)
	}
}

// A new user gets an empty Ichiwa folder; a folder with no data under
// the other name stays as it is.
func TestNoDataToMove(t *testing.T) {
	base := t.TempDir()
	writeFiles(t, filepath.Join(base, "一集"), map[string]string{"window-state.json": "{}"})
	dir, left, err := settleDataDir(base)
	if err != nil || left != "" {
		t.Fatalf("left %q, %v", left, err)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("no folder: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(base, "一集", "window-state.json")); err != nil {
		t.Fatal(err)
	}
}
