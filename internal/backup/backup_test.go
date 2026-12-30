package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
)

var day = time.Date(2026, 1, 14, 9, 0, 0, 0, time.UTC)

func open(t *testing.T, path string) *storage.Database {
	t.Helper()
	db, err := storage.New(path, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, folder string) int {
	t.Helper()
	days, err := List(folder)
	check(t, err)
	return len(days)
}

func TestDailyAndRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	db := open(t, path)
	b := New(db, path)
	check(t, b.Daily(day))
	if count(t, b.Dir) != 0 {
		t.Fatal("an empty database was copied")
	}

	check(t, db.InsertSession(&storage.WorkSession{StartTime: day, Note: "first"}))
	check(t, b.Daily(day))
	check(t, db.InsertSession(&storage.WorkSession{StartTime: day.Add(time.Hour), Note: "second"}))
	check(t, b.Daily(day.Add(time.Hour))) // keeps the copy from the morning

	if _, err := b.Restore(filepath.Join(b.Dir, "kairos-2020-01-01.db"), path, day); err == nil {
		t.Fatal("restored a copy that doesn't exist")
	}
	junk := filepath.Join(t.TempDir(), "junk.db")
	check(t, os.WriteFile(junk, []byte("not a database, only some text"), 0o600))
	if _, err := b.Restore(junk, path, day); err == nil {
		t.Fatal("restored a file that isn't a database")
	}

	before, err := b.Restore(filepath.Join(b.Dir, "kairos-2026-01-14.db"), path, day)
	check(t, err)
	for file, want := range map[string]int{path: 1, before: 2} {
		sessions, err := open(t, file).GetSessionsInRange(day, day)
		check(t, err)
		if len(sessions) != want {
			t.Errorf("%s has %d sessions, want %d", file, len(sessions), want)
		}
	}
}

func TestOldCopiesAreRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	db := open(t, path)
	check(t, db.InsertSession(&storage.WorkSession{StartTime: day}))
	b := New(db, path)
	check(t, os.MkdirAll(b.Dir, 0o755))
	own := filepath.Join(b.Dir, "kairos-old.db")
	check(t, os.WriteFile(own, nil, 0o600))
	for i := 500; i > 0; i-- {
		check(t, os.WriteFile(filepath.Join(b.Dir, nameFor(day.AddDate(0, 0, -i))), nil, 0o600))
	}
	check(t, b.Daily(day))

	days, err := List(b.Dir)
	check(t, err)
	// 14 days from 1 to 14 January, and the first days of February to December.
	if len(days) != 25 || days[0] != "2026-01-14" || days[13] != "2026-01-01" || days[14] != "2025-12-01" || days[24] != "2025-02-01" {
		t.Fatalf("%d copies: %v", len(days), days)
	}
	if _, err := os.Stat(own); err != nil {
		t.Fatal("removed a file that isn't a copy")
	}
}

func TestSecondFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	db := open(t, path)
	check(t, db.InsertSession(&storage.WorkSession{StartTime: day}))
	b := New(db, path)
	folder := filepath.Join(t.TempDir(), "synced")
	if b.SetFolder(folder, day) == nil || b.SetFolder("synced", day) == nil {
		t.Fatal("took a folder that doesn't exist")
	}
	check(t, os.Mkdir(folder, 0o755))
	check(t, b.SetFolder(folder, day))
	if count(t, folder) != 1 {
		t.Fatal("no copy in the second folder")
	}
	check(t, os.RemoveAll(folder))
	if b.Daily(day) == nil {
		t.Fatal("no warning about the missing folder")
	}
	if count(t, b.Dir) != 1 {
		t.Fatal("the first folder has no copy")
	}
	check(t, b.SetFolder("", day))
	check(t, b.Daily(day))
}

func TestRestoreUsesValidatedSnapshot(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "data.db")
	db := open(t, dest)
	check(t, db.InsertSession(&storage.WorkSession{StartTime: day, Note: "original"}))
	source := filepath.Join(t.TempDir(), "synced.db")
	check(t, db.CopyTo(source))
	part, err := stageRestore(source, dest)
	check(t, err)
	defer os.Remove(part)
	if filepath.Dir(part) != dir {
		t.Fatal("staging and destination directories differ")
	}
	// The sync client replaces the selected backup after validation.
	check(t, os.Remove(source))
	check(t, os.WriteFile(source, []byte("different file"), 0600))
	check(t, storage.CheckFile(part))
	sessions, err := open(t, part).GetSessionsInRange(day, day)
	check(t, err)
	if len(sessions) != 1 || sessions[0].Note != "original" {
		t.Fatal("staged snapshot changed with source")
	}
}

func TestFailedRestorePreservesLiveDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.db")
	db := open(t, path)
	check(t, db.InsertSession(&storage.WorkSession{StartTime: day, Note: "still here"}))
	bad := filepath.Join(dir, "invalid.db")
	check(t, os.WriteFile(bad, []byte("damaged"), 0600))
	for _, source := range []string{bad, dir} {
		if _, err := New(db, path).Restore(source, path, day); err == nil {
			t.Fatal("accepted invalid backup")
		}
	}
	sessions, err := db.GetSessionsInRange(day, day)
	check(t, err)
	if len(sessions) != 1 || sessions[0].Note != "still here" {
		t.Fatal("live data changed")
	}
	parts, err := filepath.Glob(filepath.Join(dir, "*.part"))
	check(t, err)
	if len(parts) != 0 {
		t.Errorf("left temporary data %v", parts)
	}
}
