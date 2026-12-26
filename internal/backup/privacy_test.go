//go:build unix

package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
)

func requireMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Lstat(path)
	check(t, err)
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s mode %04o, want %04o", path, got, want)
	}
}

func TestPrivateDataAndBackups(t *testing.T) {
	parent := t.TempDir()
	check(t, os.Chmod(parent, 0755))
	dir := filepath.Join(parent, ".kairos")
	path := filepath.Join(dir, "data.db")
	db := open(t, path)
	b := New(db, path)
	check(t, db.InsertSession(&storage.WorkSession{StartTime: day, Note: "first"}))
	check(t, b.Daily(day))
	shared := t.TempDir()
	check(t, os.Chmod(shared, 0755))
	check(t, b.SetFolder(shared, day))
	daily := filepath.Join(b.Dir, nameFor(day))
	before, err := b.Restore(daily, path, day)
	check(t, err)
	requireMode(t, parent, 0755)
	requireMode(t, shared, 0755)
	requireMode(t, dir, 0700)
	requireMode(t, b.Dir, 0700)
	for _, file := range []string{daily, path, before, filepath.Join(shared, nameFor(day))} {
		requireMode(t, file, 0600)
	}

	history := filepath.Join(dir, "history")
	check(t, os.Mkdir(history, 0755))
	archive := filepath.Join(history, "2026-01.md")
	untouched := filepath.Join(b.Dir, "personal.txt")
	for _, file := range []string{archive, untouched} {
		check(t, os.WriteFile(file, []byte("existing"), 0644))
	}
	for _, file := range []string{archive, untouched, daily, path, before} {
		check(t, os.Chmod(file, 0644))
	}
	for _, folder := range []string{dir, b.Dir, history} {
		check(t, os.Chmod(folder, 0755))
	}
	open(t, path)
	for _, folder := range []string{dir, b.Dir, history} {
		requireMode(t, folder, 0700)
	}
	for _, file := range []string{archive, daily, path, before} {
		requireMode(t, file, 0600)
	}
	requireMode(t, untouched, 0644)
}

func TestDatabaseRejectsLinks(t *testing.T) {
	root := t.TempDir()
	original := filepath.Join(root, "original.db")
	check(t, open(t, original).Close())
	check(t, os.Chmod(original, 0644))
	path := filepath.Join(root, "linked.db")
	for _, link := range []func(string, string) error{os.Symlink, os.Link} {
		check(t, link(original, path))
		if db, err := storage.New(path, time.UTC); err == nil {
			db.Close()
			t.Error("opened linked database")
		}
		requireMode(t, original, 0644)
		check(t, os.Remove(path))
	}
}

func TestRestoreIgnoresPredictableTempLink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.db")
	db := open(t, path)
	b := New(db, path)
	check(t, db.InsertSession(&storage.WorkSession{StartTime: day}))
	check(t, b.Daily(day))
	untouched := filepath.Join(dir, "other.txt")
	check(t, os.WriteFile(untouched, []byte("keep"), 0600))
	check(t, os.Symlink(untouched, path+".part"))
	_, err := b.Restore(filepath.Join(b.Dir, nameFor(day)), path, day)
	check(t, err)
	data, err := os.ReadFile(untouched)
	check(t, err)
	if string(data) != "keep" {
		t.Fatal("restore wrote through an unrelated symlink")
	}
}

func TestUpgradeDoesNotFollowHistoryLink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".kairos")
	check(t, os.Mkdir(dir, 0700))
	other := t.TempDir()
	check(t, os.Chmod(other, 0755))
	check(t, os.Symlink(other, filepath.Join(dir, "history")))
	if db, err := storage.New(filepath.Join(dir, "data.db"), time.UTC); err == nil {
		db.Close()
		t.Fatal("accepted linked history directory")
	}
	requireMode(t, other, 0755)
}

func TestCustomDatabaseRequiresProtectedParents(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "custom")
	check(t, os.Mkdir(dir, 0755))
	check(t, os.Chmod(dir, 0755))
	path := filepath.Join(dir, "hours.db")
	check(t, open(t, path).Close())
	requireMode(t, dir, 0755)
	check(t, os.Chmod(path, 0644))
	defer os.Chmod(root, 0700)
	for _, shared := range []string{root, dir} {
		check(t, os.Chmod(shared, 0777))
		for _, name := range []string{path, filepath.Join(dir, "new.db")} {
			if db, err := storage.New(name, time.UTC); err == nil {
				db.Close()
				t.Errorf("accepted shared directory %q", shared)
			}
		}
		requireMode(t, shared, 0777)
		requireMode(t, path, 0644)
		if _, err := os.Stat(filepath.Join(dir, "new.db")); !os.IsNotExist(err) {
			t.Fatal("created database in shared location")
		}
		check(t, os.Chmod(shared, 0700))
	}
	link := filepath.Join(root, "linked")
	check(t, os.Symlink(dir, link))
	if db, err := storage.New(filepath.Join(link, "hours.db"), time.UTC); err == nil {
		db.Close()
		t.Fatal("accepted linked parent")
	}
	requireMode(t, path, 0644)
}
