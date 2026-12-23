package storage

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kairos/internal/work"
)

const leaveDateFormat = "2006-01-02"

const createLeaveTable = `CREATE TABLE IF NOT EXISTS leave_entries (
	id TEXT PRIMARY KEY,
	date TEXT NOT NULL,
	type TEXT NOT NULL,
	minutes INTEGER NOT NULL,
	full_day INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	start_time TEXT NOT NULL DEFAULT '',
	end_time TEXT NOT NULL DEFAULT ''
)`

// LeaveEntry is leave on one calendar day. Unlike sessions, Date is the local
// calendar date and is never converted to UTC.
type LeaveEntry struct {
	ID      string         `json:"id"`
	Date    time.Time      `json:"date"`
	Type    work.LeaveType `json:"type"`
	Minutes int            `json:"minutes"` // used, without the part that was worked instead
	Booked  int            `json:"-"`       // entered
	Fixed   bool           `json:"-"`       // stays, whatever else is worked that day
	FullDay bool           `json:"full_day"`
	Note    string         `json:"note,omitempty"`
	// Start and End are the clock times of part of a day, as HH:MM, or both empty
	// when nobody knows them. Lunch in between doesn't count, so Minutes can be less.
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
}

// Timed reports whether the entry has clock times.
func (e LeaveEntry) Timed() bool { return e.Start != "" }

// insertLeave saves one entry that has its ID.
func insertLeave(db execer, e *LeaveEntry, createdAt string) error {
	_, err := db.Exec(
		`INSERT INTO leave_entries (id, date, type, minutes, full_day, note, created_at, start_time, end_time)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Date.Format(leaveDateFormat), string(e.Type), e.Minutes, e.FullDay, e.Note, createdAt, e.Start, e.End)
	return err
}

// LeaveTimes are the clock times of an entry that had none.
type LeaveTimes struct {
	ID    string `json:"id"`
	Start string `json:"start"`
	End   string `json:"end"`
}

// AddLeaveTimes adds the times and changes nothing else. All of them are saved, or
// none if an entry is gone, is a full day or has times already.
func (d *Database) AddLeaveTimes(times []LeaveTimes) error {
	return d.inTransaction(func(tx *sql.Tx) error {
		for _, t := range times {
			res, err := tx.Exec(
				`UPDATE leave_entries SET start_time = ?, end_time = ? WHERE id = ? AND start_time = '' AND NOT full_day`,
				t.Start, t.End, t.ID)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 0 {
				return fmt.Errorf("a leave entry has changed meanwhile")
			}
		}
		return nil
	})
}

// Hours returns the length of the leave in hours.
func (e LeaveEntry) Hours() float64 {
	return float64(e.Minutes) / 60
}

// InsertLeave saves all entries, or none of them if one fails.
func (d *Database) InsertLeave(entries []LeaveEntry) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	createdAt := time.Now().UTC().Format("2006-01-02T15:04:05")
	for i := range entries {
		e := &entries[i]
		if e.ID == "" {
			e.ID = uuid.New().String()
		}
		if err := insertLeave(tx, e, createdAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetLeaveAdjuster sets what works out how much of the booked leave is used. The
// database doesn't know the planned hours, so the tracker does it.
func (d *Database) SetLeaveAdjuster(adjust func([]LeaveEntry) ([]LeaveEntry, error)) {
	d.adjustLeave = adjust
}

// GetLeaveInRange returns the leave used from the start day to the end day,
// inclusive. Hours that were worked instead are taken off.
func (d *Database) GetLeaveInRange(start, end time.Time) ([]LeaveEntry, error) {
	entries, err := d.GetBookedLeave(start, end)
	if err != nil || d.adjustLeave == nil || len(entries) == 0 {
		return entries, err
	}
	return d.adjustLeave(entries)
}

// GetBookedLeave returns leave as it was entered.
func (d *Database) GetBookedLeave(start, end time.Time) ([]LeaveEntry, error) {
	loc := d.Location()
	return d.queryLeave(`WHERE date >= ? AND date <= ?`,
		start.In(loc).Format(leaveDateFormat), end.In(loc).Format(leaveDateFormat))
}

// GetLeaveByID finds one entry by its full ID or a prefix of at least 8 characters.
func (d *Database) GetLeaveByID(id string) (*LeaveEntry, error) {
	if len(id) < 8 || strings.ContainsAny(id, "%_") {
		return nil, fmt.Errorf("invalid leave ID: %s", id)
	}
	entries, err := d.queryLeave(`WHERE id LIKE ?`, id+"%")
	if err != nil {
		return nil, err
	}
	switch len(entries) {
	case 0:
		return nil, fmt.Errorf("no leave found with ID %s", id)
	case 1:
		return &entries[0], nil
	}
	return nil, fmt.Errorf("ID %s matches more than one entry; use the full ID", id)
}

// DeleteLeave removes one entry by its full ID.
func (d *Database) DeleteLeave(id string) error {
	res, err := d.db.Exec(`DELETE FROM leave_entries WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// SetFullDays gives every full day of leave the minutes that it is worth now.
func (d *Database) SetFullDays(minutes func(LeaveEntry) int) error {
	entries, err := d.queryLeave(`WHERE full_day`)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if worth := minutes(e); worth != e.Minutes {
			if _, err := d.db.Exec(`UPDATE leave_entries SET minutes = ? WHERE id = ?`, worth, e.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// SettleLeave saves the used part as all there is, before the sessions that show
// it are removed.
func (d *Database) SettleLeave(entries []LeaveEntry) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range entries {
		if e.Minutes == e.Booked {
			continue
		}
		if _, err := tx.Exec(`UPDATE leave_entries SET minutes = ?, full_day = 0 WHERE id = ?`, e.Minutes, e.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CountLeave is the number of entries of one type.
func (d *Database) CountLeave(leaveType work.LeaveType) (count int, err error) {
	err = d.db.QueryRow(`SELECT COUNT(*) FROM leave_entries WHERE type = ?`, string(leaveType)).Scan(&count)
	return count, err
}

func (d *Database) queryLeave(where string, args ...interface{}) ([]LeaveEntry, error) {
	rows, err := d.db.Query(
		`SELECT id, date, type, minutes, full_day, note, start_time, end_time FROM leave_entries `+where+
			` ORDER BY date ASC, created_at ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []LeaveEntry
	for rows.Next() {
		var e LeaveEntry
		var date, leaveType string
		if err := rows.Scan(&e.ID, &date, &leaveType, &e.Minutes, &e.FullDay, &e.Note, &e.Start, &e.End); err != nil {
			return nil, err
		}
		if e.Date, err = time.ParseInLocation(leaveDateFormat, date, d.Location()); err != nil {
			return nil, err
		}
		e.Type, e.Booked = work.LeaveType(leaveType), e.Minutes
		e.Fixed = e.Timed() || e.Type == work.LeaveSick && !e.FullDay
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
