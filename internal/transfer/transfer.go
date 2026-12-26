package transfer

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kairos/internal/config"
	"github.com/kairos/internal/privatefile"
	"github.com/kairos/internal/storage"
)

var (
	// Historical Markdown has no structured source to rebuild on import.
	archiveMarkup = regexp.MustCompile(`\][\t ]*[(:]|<[a-zA-Z/!?][^>]*>`)
	archiveName   = regexp.MustCompile(`^\d{4}-\d\d\.md$`)
	beforeName    = regexp.MustCompile(`^before-import-[\d-]+\.kairos$`)
)

// Kairos is all the data on this computer.
type Kairos struct {
	db  *storage.Database
	dir string // of the database

	settings     config.Settings
	saveSettings func(config.Settings) error
}

// New takes what is in the config file and how to change it.
func New(db *storage.Database, databasePath string, settings config.Settings, save func(config.Settings) error) *Kairos {
	return &Kairos{db: db, dir: filepath.Dir(databasePath), settings: settings, saveSettings: save}
}

// Mode is what happens to entries that are only on this computer.
type Mode string

const (
	Replace Mode = "replace" // they go, so both computers have the same
	Merge   Mode = "merge"   // they stay
)

// Options are the person's choice for an import.
type Options struct {
	Mode Mode `json:"mode"`
	// Settings also takes the plan, country, overtime start and colors from the
	// file when merging. Replace always does.
	Settings bool `json:"settings"`
}

// Preview says what an import would do, before anything is changed.
type Preview struct {
	Created time.Time `json:"created"`
	File    Totals    `json:"file"`
	Here    Totals    `json:"here"`
	Merge   Changes   `json:"merge"`
	Empty   bool      `json:"empty"` // nothing is here yet, so there is nothing to choose
	// Recommended is replace if this computer has nothing that the file lacks.
	Recommended Mode `json:"recommended"`
	Browser     bool `json:"browser"` // the file has colors and reminders
	// OtherTimeZone is set if times would show differently here.
	OtherTimeZone bool `json:"otherTimeZone"`
}

// Result is what an import did.
type Result struct {
	Now     Totals  `json:"now"`
	Changes Changes `json:"changes"` // when merging
	// Before is the file with what was here before.
	Before string `json:"before"`
	// Browser is for the extension to keep, if it is part of the import.
	Browser json.RawMessage `json:"browser,omitempty"`
}

// FileName is the usual name for an export.
func FileName(now time.Time) string { return "kairos-" + now.Format("2006-01-02-1504") + Extension }

// Export returns the file with everything on this computer. browser is what the
// extension keeps itself, or nil.
func (k *Kairos) Export(browser json.RawMessage, now time.Time) ([]byte, error) {
	hours, err := k.db.Snapshot()
	if err != nil {
		return nil, err
	}
	archive, err := k.archive()
	if err != nil {
		return nil, err
	}
	file, err := encodeSnapshot(hours, archive, k.settings, browser, now)
	if err != nil {
		return nil, err
	}
	// Better to hear it now than on the other computer.
	if _, err := Read(file); err != nil {
		return nil, fmt.Errorf("the export didn't work: %w", err)
	}
	return file, nil
}

func encodeSnapshot(hours *storage.Snapshot, archive map[string]string, settings config.Settings, browser json.RawMessage, now time.Time) ([]byte, error) {
	moved := *hours
	moved.Preferences = movedPreferences(&storage.Snapshot{}, hours)
	return (&Contents{Hours: &moved, Settings: settings, Archive: archive, Browser: browser, Created: now}).encode()
}

// Preview compares a file with what is here.
func (k *Kairos) Preview(file []byte, now time.Time) (*Preview, error) {
	c, err := Read(file)
	if err != nil {
		return nil, err
	}
	here, err := k.db.Snapshot()
	if err != nil {
		return nil, err
	}
	loc := k.db.Location()
	_, changes := merge(here, c.Hours, false, now, loc)
	p := &Preview{
		Created: c.Created, File: totalsOf(c.Hours, loc), Here: totalsOf(here, loc), Merge: changes,
		Empty: isEmpty(here), Recommended: Merge, Browser: len(c.Browser) > 0,
	}
	if changes.OnlyHere == 0 && changes.Newer == 0 {
		p.Recommended = Replace
	}
	if c.Settings.TimeZone == "" {
		_, there := c.Created.Zone()
		_, offset := c.Created.In(loc).Zone()
		p.OtherTimeZone = there != offset
	}
	return p, nil
}

func isEmpty(s *storage.Snapshot) bool {
	return len(s.Sessions)+len(s.Leave)+len(s.Holidays)+len(s.Memories) == 0
}

// Import brings in a file. What was here is saved to a file first, and if a step
// fails everything stays as it was. browser is what the extension keeps now.
func (k *Kairos) Import(file []byte, options Options, browser json.RawMessage, now time.Time) (*Result, error) {
	return k.bring(file, options, browser, now, false)
}

// bring is Import. exact also removes archived months that the file lacks, which
// is right only to undo an import: such a month may be the only record.
func (k *Kairos) bring(file []byte, options Options, browser json.RawMessage, now time.Time, exact bool) (*Result, error) {
	c, err := Read(file)
	if err != nil {
		return nil, err
	}
	if options.Mode != Replace && options.Mode != Merge {
		return nil, fmt.Errorf("unknown way to import: %q", options.Mode)
	}
	settings := options.Settings || options.Mode == Replace
	result := &Result{}
	var undo []func() error
	var old, months map[string]string

	err = k.db.ChangeAll(func(here *storage.Snapshot) (*storage.Snapshot, error) {
		old, err = k.archive()
		if err != nil {
			return nil, err
		}
		months = c.Archive
		if !exact {
			months = mergeArchive(old, c.Archive, options.Mode)
		}
		var next *storage.Snapshot
		if options.Mode == Replace {
			next = c.Hours
			next.Preferences = movedPreferences(here, c.Hours)
			result.Changes = Changes{Skipped: []Skipped{}}
		} else {
			next, result.Changes = merge(here, c.Hours, settings, now, k.db.Location())
		}
		// Undo must be able to save the combined state before restoring it.
		nextSettings, nextBrowser := k.settings, browser
		if settings {
			nextSettings, nextBrowser = c.Settings, c.Browser
		}
		if _, err := encodeSnapshot(next, months, nextSettings, nextBrowser, now); err != nil {
			return nil, fmt.Errorf("the combined data could not be saved for undo: %w", err)
		}
		if result.Before, err = k.saveBefore(here, old, browser, now); err != nil {
			return nil, fmt.Errorf("nothing was imported, because what is here couldn't be saved first: %w", err)
		}
		result.Now = totalsOf(next, k.db.Location())
		return next, nil
	}, func() error {
		undo = append(undo, func() error { return k.setArchive(old) })
		if err := k.setArchive(months); err != nil {
			return err
		}
		if !settings {
			return nil
		}
		undo = append(undo, func() error { return k.saveSettings(k.settings) })
		return k.saveSettings(c.Settings)
	})
	if err != nil {
		// The database is back already.
		for _, back := range undo {
			err = errors.Join(err, back())
		}
		return nil, err
	}
	if settings {
		k.settings = c.Settings
		result.Browser = c.Browser
	}
	return result, nil
}

// Undo puts back what was here before an import.
func (k *Kairos) Undo(before string, browser json.RawMessage, now time.Time) (*Result, error) {
	if !beforeName.MatchString(before) {
		return nil, fmt.Errorf("unknown import: %q", before)
	}
	file, err := ReadFile(k.BeforePath(before))
	if err != nil {
		return nil, err
	}
	return k.bring(file, Options{Mode: Replace}, browser, now, true)
}

// BeforePath is where the file with that name is.
func (k *Kairos) BeforePath(name string) string { return filepath.Join(k.dir, "backups", name) }

func (k *Kairos) saveBefore(here *storage.Snapshot, archive map[string]string, browser json.RawMessage, now time.Time) (string, error) {
	file, err := encodeSnapshot(here, archive, k.settings, browser, now)
	if err != nil {
		return "", err
	}
	if err := privatefile.Dir(filepath.Join(k.dir, "backups")); err != nil {
		return "", err
	}
	// Two imports in the same second must not share a file.
	for i := 1; ; i++ {
		name := fmt.Sprintf("before-import-%s-%d%s", now.Format("2006-01-02-150405"), i, Extension)
		f, err := os.OpenFile(k.BeforePath(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(file)
		return name, errors.Join(err, f.Close())
	}
}

// removedMark is in the file of a month whose entries were removed from the
// database (see the archive package), so the file is all that is left of it.
const removedMark = "*Removed from the database: "

// mergeArchive never drops a month. If both have it, the only record of it wins,
// and otherwise the file when replacing.
func mergeArchive(here, file map[string]string, mode Mode) map[string]string {
	months := make(map[string]string)
	maps.Copy(months, file)
	for name, text := range here {
		other, both := file[name]
		only, otherOnly := strings.Contains(text, removedMark), strings.Contains(other, removedMark)
		if !both || (only && !otherOnly) || (only == otherOnly && mode == Merge) {
			months[name] = text
		}
	}
	return months
}

func (k *Kairos) archive() (map[string]string, error) {
	months := make(map[string]string)
	remaining := int64(maxFileBytes)
	entries, err := os.ReadDir(filepath.Join(k.dir, "history"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !archiveName.MatchString(entry.Name()) {
			continue
		}
		text, err := readLimited(filepath.Join(k.dir, "history", entry.Name()), min(remaining, maxTextBytes))
		if errors.Is(err, errFileSize) {
			return nil, fmt.Errorf("archived months can be at most 1 MiB each: %w", err)
		}
		if err != nil {
			return nil, err
		}
		months[entry.Name()] = string(text)
		remaining -= int64(len(text))
	}
	return months, nil
}

// setArchive makes months the only ones in the history folder. Other files there
// are the person's own.
func (k *Kairos) setArchive(months map[string]string) error {
	now, err := k.archive()
	if err != nil {
		return err
	}
	folder := filepath.Join(k.dir, "history")
	if len(months) > 0 {
		if err := privatefile.Dir(folder); err != nil {
			return err
		}
	}
	var names []string
	for name := range months {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if text, ok := now[name]; ok && text == months[name] {
			continue
		}
		if err := privatefile.Write(filepath.Join(folder, name), months[name]); err != nil {
			return err
		}
	}
	for name := range now {
		if _, ok := months[name]; !ok {
			if err := os.Remove(filepath.Join(folder, name)); err != nil {
				return err
			}
		}
	}
	return nil
}
