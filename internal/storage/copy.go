package storage

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/kairos/internal/privatefile"
)

// CopyTo writes a complete copy of the database to a new file, also while another
// Kairos is using it.
func (d *Database) CopyTo(path string) error {
	if err := privatefile.CheckDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	if err := reserveDatabase(path); err != nil {
		return err
	}
	_, err := d.db.Exec(`VACUUM INTO ?`, path)
	if err == nil {
		err = privatefile.Tighten(path)
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// IsEmpty reports whether neither work nor leave was ever recorded.
func (d *Database) IsEmpty() (bool, error) {
	var found bool
	err := d.db.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM work_sessions) OR EXISTS (SELECT 1 FROM leave_entries)`).Scan(&found)
	return !found, err
}

// CheckFile makes sure that a file is an undamaged Kairos database.
func CheckFile(path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("there is no backup %s", path)
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRow(`PRAGMA quick_check(1)`).Scan(&result); err != nil || result != "ok" {
		return fmt.Errorf("%s is damaged or not a Kairos backup", path)
	}
	var sessions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM work_sessions`).Scan(&sessions); err != nil {
		return fmt.Errorf("%s is not a Kairos backup", path)
	}
	return nil
}
