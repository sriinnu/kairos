package storage

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Import is entries that are saved together, such as those from a timesheet.
type Import struct {
	Sessions []WorkSession
	Leave    []LeaveEntry
	// Holidays are public holidays, by date as YYYY-MM-DD.
	Holidays map[string]string
}

// SaveImport saves everything, or nothing if one entry fails. The entries get
// their IDs, and only holidays that were new are left in Holidays.
func (d *Database) SaveImport(entries *Import) error {
	return d.inTransaction(func(tx *sql.Tx) error {
		now := time.Now().UTC().Format(sessionTimeFormat)
		for i := range entries.Sessions {
			session := &entries.Sessions[i]
			if err := insertSession(tx, session); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO session_changes (session_id, kind, changed_at) VALUES (?, ?, ?)`,
				session.ID, string(SessionAdded), now); err != nil {
				return err
			}
		}
		for i := range entries.Leave {
			e := &entries.Leave[i]
			e.ID = uuid.New().String()
			if err := insertLeave(tx, e, now); err != nil {
				return err
			}
		}
		for date, name := range entries.Holidays {
			// A holiday the person named or changed stays as it is.
			res, err := tx.Exec(`INSERT OR IGNORE INTO holidays (date, name, kind, off, yearly) VALUES (?, ?, 'public', 1, 0)`, date, name)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 0 {
				delete(entries.Holidays, date)
			}
		}
		return nil
	})
}

// DeleteImport removes entries again. Those that are gone already don't matter.
func (d *Database) DeleteImport(sessions, leave, holidays []string) error {
	return d.inTransaction(func(tx *sql.Tx) error {
		for _, part := range []struct {
			query string
			keys  []string
		}{
			{`DELETE FROM session_breaks WHERE session_id IN (%s)`, sessions},
			{`DELETE FROM session_changes WHERE session_id IN (%s)`, sessions},
			{`DELETE FROM work_sessions WHERE id IN (%s)`, sessions},
			{`DELETE FROM leave_entries WHERE id IN (%s)`, leave},
			{`DELETE FROM holidays WHERE kind = 'public' AND date IN (%s)`, holidays},
		} {
			if len(part.keys) == 0 {
				continue
			}
			args := make([]interface{}, len(part.keys))
			for i, key := range part.keys {
				args[i] = key
			}
			places := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
			if _, err := tx.Exec(fmt.Sprintf(part.query, places), args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func (d *Database) inTransaction(change func(tx *sql.Tx) error) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := change(tx); err != nil {
		return err
	}
	return tx.Commit()
}
