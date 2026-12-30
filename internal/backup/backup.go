// Package backup keeps dated copies of the hours, so that a deleted or damaged
// database can be brought back.
package backup

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/kairos/internal/privatefile"
	"github.com/kairos/internal/storage"
)

const (
	preference = "backup"
	dayFormat  = "2006-01-02"

	keepDays   = 14
	keepMonths = 12
)

// Only files with this name are ever removed. Anything else in the folder is the
// person's own.
var fileName = regexp.MustCompile(`^kairos-(\d{4}-\d\d-\d\d)\.db$`)

// Settings are what the person chose.
type Settings struct {
	// Folder gets a second copy, such as one that is synced to another computer.
	Folder string `json:"folder"`
}

// Backups are the copies of one database.
type Backups struct {
	db *storage.Database
	// Dir is the folder next to the database.
	Dir string
}

func New(db *storage.Database, databasePath string) *Backups {
	return &Backups{db: db, Dir: filepath.Join(filepath.Dir(databasePath), "backups")}
}

func (b *Backups) Settings() (Settings, error) {
	var s Settings
	_, err := b.db.GetPreference(preference, &s)
	return s, err
}

// SetFolder chooses the folder for the second copy, or none, and saves one there
// right away to show that it works.
func (b *Backups) SetFolder(folder string, now time.Time) error {
	if folder != "" {
		folder = filepath.Clean(folder)
		if !filepath.IsAbs(folder) {
			return fmt.Errorf("enter the whole path of the folder")
		}
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			return fmt.Errorf("there is no folder %s", folder)
		}
		if err := b.save(folder, now); err != nil {
			return err
		}
	}
	return b.db.SetPreference(preference, Settings{Folder: folder})
}

// Daily saves the first copy of the day where there is none yet.
func (b *Backups) Daily(now time.Time) error { return b.each(now, false) }

// Now saves a copy in place of the one from earlier today.
func (b *Backups) Now(now time.Time) error { return b.each(now, true) }

func (b *Backups) each(now time.Time, again bool) error {
	// An empty database is a new one, or one that was lost. Copies of it would
	// push out the good ones.
	if empty, err := b.db.IsEmpty(); err != nil || empty {
		return err
	}
	settings, err := b.Settings()
	if err != nil {
		return err
	}
	if err := privatefile.Dir(b.Dir); err != nil {
		return fmt.Errorf("no backup: %w", err)
	}
	folders := []string{b.Dir}
	if settings.Folder != "" {
		folders = append(folders, settings.Folder)
	}
	var failed error
	for _, folder := range folders {
		if _, err := os.Stat(filepath.Join(folder, nameFor(now))); err == nil && !again {
			continue
		}
		if err := b.save(folder, now); err != nil {
			failed = err // the other folder still gets its copy
		}
	}
	return failed
}

func nameFor(day time.Time) string { return "kairos-" + day.Format(dayFormat) + ".db" }

func (b *Backups) save(folder string, now time.Time) error {
	if _, err := os.Stat(folder); err != nil {
		return fmt.Errorf("no backup, because the folder %s can't be found", folder)
	}
	// Nobody should find half a copy under the final name.
	part := filepath.Join(folder, ".kairos-"+rand.Text()+".part")
	if err := b.db.CopyTo(part); err != nil {
		return fmt.Errorf("no backup in %s: %w", folder, err)
	}
	defer os.Remove(part)
	if err := os.Rename(part, filepath.Join(folder, nameFor(now))); err != nil {
		return fmt.Errorf("no backup: %w", err)
	}
	return tidy(folder)
}

// tidy keeps the last days, and the first copy of each of the last months.
func tidy(folder string) error {
	days, err := List(folder)
	if err != nil {
		return err
	}
	keep := make(map[string]bool)
	for i, day := range days {
		if i < keepDays {
			keep[day] = true
		}
	}
	var months []string
	for i := range days {
		oldest := i == len(days)-1 || days[i+1][:7] != days[i][:7]
		if oldest && len(months) < keepMonths {
			months = append(months, days[i])
			keep[days[i]] = true
		}
	}
	for _, day := range days {
		if !keep[day] {
			if err := os.Remove(filepath.Join(folder, "kairos-"+day+".db")); err != nil {
				return err
			}
		}
	}
	return nil
}

// List returns the days that have a copy in a folder, the newest first.
func List(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var days []string
	for _, entry := range entries {
		if match := fileName.FindStringSubmatch(entry.Name()); match != nil && !entry.IsDir() {
			days = append(days, match[1])
		}
	}
	slices.Sort(days)
	slices.Reverse(days)
	return days, nil
}

// Restore puts a copy in place of the database and returns where the hours from
// before went. It closes the database, so nothing can be read from it afterwards.
func (b *Backups) Restore(copyPath, databasePath string, now time.Time) (before string, err error) {
	part, err := stageRestore(copyPath, databasePath)
	if err != nil {
		return "", err
	}
	defer os.Remove(part)
	before, err = b.Before("restore", now)
	if err != nil {
		return "", err
	}
	if err := b.db.Close(); err != nil {
		return "", err
	}
	return before, os.Rename(part, databasePath)
}

// Validate the exact private copy that will be installed. The original may
// change while the recovery backup is being made, especially on synced drives.
func stageRestore(source, destination string) (string, error) {
	f, err := privatefile.OpenRegular(source)
	if err != nil {
		return "", err
	}
	defer f.Close()
	part, err := privatefile.Stage(destination, f)
	if err != nil {
		return "", err
	}
	if err := storage.CheckFile(part); err != nil {
		os.Remove(part)
		return "", fmt.Errorf("%s is damaged or not a Kairos backup", source)
	}
	return part, nil
}
