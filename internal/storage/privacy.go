package storage

import (
	"os"
	"path/filepath"
	"regexp"

	"github.com/kairos/internal/privatefile"
)

// Reserve the empty file before SQLite writes the first page, including VACUUM INTO.
func reserveDatabase(path string) error {
	f, err := privatefile.Create(path)
	if err != nil {
		return err
	}
	return f.Close()
}

// Match only files produced by Kairos. Leave unrelated user files untouched.
var dataFiles = map[string]*regexp.Regexp{
	"history": regexp.MustCompile(`^\d{4}-\d\d\.md$`),
	"backups": regexp.MustCompile(`^(kairos-\d{4}-\d\d-\d\d\.db|` +
		`before-(batch-edit|batch-delete|clean-\d{4}-\d\d|leave-times|undo-import|restore)-\d{4}-\d\d-\d\d-\d{6}\.db|` +
		`before-import-\d{4}-\d\d-\d\d-\d{6}-\d+\.kairos)$`),
}

func protectExisting(folder string, pattern *regexp.Regexp) error {
	if _, err := os.Lstat(folder); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := privatefile.Dir(folder); err != nil {
		return err
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !pattern.MatchString(entry.Name()) {
			continue
		}
		if err := privatefile.Tighten(filepath.Join(folder, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func prepareDatabase(path string) error {
	dir := filepath.Dir(path)
	if filepath.Base(dir) == ".kairos" {
		if err := privatefile.Dir(dir); err != nil {
			return err
		}
		for sub, pattern := range dataFiles {
			if err := protectExisting(filepath.Join(dir, sub), pattern); err != nil {
				return err
			}
		}
	} else if err := privatefile.EnsureDirectory(dir); err != nil {
		return err
	} else if err := privatefile.CheckDataDirectory(dir); err != nil {
		return err
	}
	if err := reserveDatabase(path); err != nil && !os.IsExist(err) {
		return err
	}
	if err := privatefile.Tighten(path); err != nil {
		return err
	}
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if err := privatefile.Tighten(path + suffix); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
