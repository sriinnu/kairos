package storage

import (
	"fmt"
	"time"

	"github.com/kairos/internal/work"
)

// createHolidaysTable holds the person's own holidays, and changes to the public
// ones of their country, such as one that they work on.
const createHolidaysTable = `CREATE TABLE IF NOT EXISTS holidays (
	date TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL,
	off REAL NOT NULL,
	yearly INTEGER NOT NULL DEFAULT 0
)`

// Holiday is a day on which less has to be worked. Off is the free part of the
// day: 1 for all of it, 0.5 for half, and 0 for a holiday that is worked.
type Holiday struct {
	Date   time.Time
	Name   string
	Kind   work.HolidayKind
	Off    float64
	Yearly bool // also on this day in later years
}

// SaveHoliday adds a holiday or replaces the one on that date.
func (d *Database) SaveHoliday(h *Holiday) error {
	if h.Name == "" {
		return fmt.Errorf("the holiday needs a name")
	}
	if h.Kind != work.HolidayPublic && h.Kind != work.HolidayOwn {
		return fmt.Errorf("unknown kind of holiday: %q", h.Kind)
	}
	if !(h.Off >= 0 && h.Off <= 1) {
		return fmt.Errorf("a holiday can be free for at most the whole day")
	}
	_, err := d.db.Exec(`INSERT OR REPLACE INTO holidays (date, name, kind, off, yearly) VALUES (?, ?, ?, ?, ?)`,
		h.Date.Format(dayFormat), h.Name, string(h.Kind), h.Off, h.Yearly)
	return err
}

func (d *Database) DeleteHoliday(date time.Time) error {
	_, err := d.db.Exec(`DELETE FROM holidays WHERE date = ?`, date.Format(dayFormat))
	return err
}

// GetHolidays returns every saved holiday, oldest first.
func (d *Database) GetHolidays() ([]Holiday, error) {
	rows, err := d.db.Query(`SELECT date, name, kind, off, yearly FROM holidays ORDER BY date`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []Holiday
	for rows.Next() {
		var h Holiday
		var date, kind string
		if err := rows.Scan(&date, &h.Name, &kind, &h.Off, &h.Yearly); err != nil {
			return nil, err
		}
		if h.Date, err = time.ParseInLocation(dayFormat, date, d.Location()); err != nil {
			return nil, err
		}
		h.Kind = work.HolidayKind(kind)
		result = append(result, h)
	}
	return result, rows.Err()
}
