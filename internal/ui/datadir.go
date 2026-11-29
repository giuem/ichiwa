package ui

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
)

// mygo names the folders of the app's data and cache after the app's
// name, which macOS gives in the user's language: 一集 in Chinese, Ichiwa
// in the others. The app keeps them under Ichiwa in every language, as on
// Windows and Linux, and moves there the data the versions before kept
// under the other names.
const dirName = "Ichiwa"

// localNames are the other names macOS gave the app's folders.
var localNames = []string{"一集"}

// leftMark is the file that marks a folder of data left, which the user
// asked not to be told of again.
const leftMark = ".ichiwa-left"

// fixDirs points the app's data and cache to their folders, before the
// app runs, and moves the data of the versions before there. It returns
// a folder of data it could not move, as the app's folder has data
// already; "" when there is none.
func fixDirs() (left string) {
	if runtime.GOOS != "darwin" {
		return ""
	}
	if base, err := os.UserConfigDir(); err == nil {
		dir, l, err := settleDataDir(base)
		if err != nil {
			log.Printf("data: moving the data of the versions before: %v", err)
		}
		if l != "" {
			log.Printf("data: %s is left, as %s has data", l, dir)
		}
		mygo.App.SetPath(mygo.PathUserData, dir)
		left = l
	}
	if base, err := os.UserCacheDir(); err == nil {
		cache := filepath.Join(base, dirName)
		if os.MkdirAll(cache, 0o755) == nil {
			mygo.App.SetPath(mygo.PathCache, cache)
			// What the versions before cached under the other names,
			// covers and episodes, goes.
			go func() {
				for _, name := range localNames {
					_ = os.RemoveAll(filepath.Join(base, name))
				}
			}()
		}
	}
	return left
}

// settleDataDir makes the folder of the app's data in base, and moves
// there the data under the other names, unless it has data already: it
// returns then the folder it left.
func settleDataDir(base string) (dir, left string, err error) {
	dir = filepath.Join(base, dirName)
	for _, name := range localNames {
		old := filepath.Join(base, name)
		if !hasData(old) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(old, leftMark)); err == nil {
			continue
		}
		if hasData(dir) {
			return dir, old, nil
		}
		if err := moveData(old, dir); err != nil {
			return dir, "", err
		}
	}
	return dir, "", os.MkdirAll(dir, 0o755)
}

// hasData tells dir holds the user's records or plugins; the rest, as
// the place of the window, is made again.
func hasData(dir string) bool {
	for _, name := range []string{"library.db", "plugins"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

// moveData moves what is in old to dir, which has no data. A dir not made
// yet is old renamed, at once; else each file of old goes over but those
// dir has, which stay. The database goes first, with its log, over what
// dir has of them.
func moveData(old, dir string) error {
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return os.Rename(old, dir)
	}
	entries, err := os.ReadDir(old)
	if err != nil {
		return err
	}
	db := func(name string) bool { return strings.HasPrefix(name, "library.db") }
	slices.SortStableFunc(entries, func(a, b os.DirEntry) int {
		switch {
		case db(a.Name()) == db(b.Name()):
			return 0
		case db(a.Name()):
			return -1
		}
		return 1
	})
	for _, e := range entries {
		to := filepath.Join(dir, e.Name())
		if _, err := os.Lstat(to); err == nil && !db(e.Name()) {
			continue
		}
		if err := os.Rename(filepath.Join(old, e.Name()), to); err != nil {
			return err
		}
	}
	// Gone, unless something stayed.
	_ = os.Remove(old)
	return nil
}

// tellLeft tells the user of the folder of data left, which the app does
// not read, and shows it in Finder when asked. It blocks: call it off the
// main thread.
func tellLeft(win *mygo.Window, dir, left string) {
	r, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  win,
		Type:    mygo.MessageWarning,
		Message: "有一份观看记录没有用上",
		Detail: fmt.Sprintf("以前的一集按系统语言把观看记录、追剧和片源存在不同的文件夹，现在都存在“%s”。"+
			"“%s”里还有一份，一集没有动它；要用那一份，退出一集，用它的内容替换“%s”里的。", dir, left, dir),
		Buttons:       []string{"在访达中显示", "好"},
		CheckboxLabel: "不再提醒",
	})
	if err != nil {
		return
	}
	if r.CheckboxChecked {
		_ = os.WriteFile(filepath.Join(left, leftMark), nil, 0o644)
	}
	if r.Button == 0 {
		mygo.Shell.ShowItemInFolder(left)
	}
}
