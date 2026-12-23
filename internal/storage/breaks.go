package storage

import (
	"database/sql"
	"math"
	"time"

	"github.com/google/uuid"
)

const sessionTimeFormat = "2006-01-02T15:04:05"

// BreakKind tells lunch, which every day has, from other time off.
type BreakKind string

const (
	BreakLunch BreakKind = "lunch"
	BreakOther BreakKind = "break"
)

// createBreaksTable holds breaks with their times. work_sessions.break_minutes
// stays the total that is taken off an ended session.
const createBreaksTable = `CREATE TABLE IF NOT EXISTS session_breaks (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	start_time TEXT NOT NULL,
	end_time TEXT
)`

// Break is time off during a session. End is nil while it lasts.
type Break struct {
	ID        string
	SessionID string
	Kind      BreakKind
	Start     time.Time
	End       *time.Time
}

// BreakMinutes adds up breaks that have ended.
func BreakMinutes(breaks []Break) (lunch, other int) {
	for _, b := range breaks {
		if b.Kind == BreakLunch {
			lunch += b.Minutes()
		} else {
			other += b.Minutes()
		}
	}
	return lunch, other
}

// Minutes is the length of a break that has ended, to the nearest minute.
func (b Break) Minutes() int {
	if b.End == nil {
		return 0
	}
	return int(math.Round(b.End.Sub(b.Start).Minutes()))
}

// SaveBreak adds a break, or updates it when it already has an ID.
func (d *Database) SaveBreak(b *Break) error {
	if b.ID == "" {
		b.ID = uuid.New().String()
	}
	var end interface{}
	if b.End != nil {
		end = b.End.UTC().Format(sessionTimeFormat)
	}
	_, err := d.db.Exec(
		`INSERT OR REPLACE INTO session_breaks (id, session_id, kind, start_time, end_time) VALUES (?, ?, ?, ?, ?)`,
		b.ID, b.SessionID, string(b.Kind), b.Start.UTC().Format(sessionTimeFormat), end)
	return err
}

func (d *Database) DeleteBreak(id string) error {
	_, err := d.db.Exec(`DELETE FROM session_breaks WHERE id = ?`, id)
	return err
}

// deleteOrphanBreaks removes the breaks of sessions that are gone.
func (d *Database) deleteOrphanBreaks() error {
	_, err := d.db.Exec(`DELETE FROM session_breaks WHERE session_id NOT IN (SELECT id FROM work_sessions)`)
	return err
}

// GetBreak returns nil if there is no such break.
func (d *Database) GetBreak(id string) (*Break, error) {
	breaks, err := d.queryBreaks(`WHERE id = ?`, id)
	if err != nil || len(breaks) == 0 {
		return nil, err
	}
	return &breaks[0], nil
}

// GetBreaks returns a session's breaks in order.
func (d *Database) GetBreaks(sessionID string) ([]Break, error) {
	return d.queryBreaks(`WHERE session_id = ?`, sessionID)
}

// GetAllBreaks returns every break, by session ID.
func (d *Database) GetAllBreaks() (map[string][]Break, error) {
	all, err := d.queryBreaks("")
	if err != nil {
		return nil, err
	}
	bySession := make(map[string][]Break)
	for _, b := range all {
		bySession[b.SessionID] = append(bySession[b.SessionID], b)
	}
	return bySession, nil
}

func (d *Database) queryBreaks(where string, args ...interface{}) ([]Break, error) {
	rows, err := d.db.Query(
		`SELECT id, session_id, kind, start_time, end_time FROM session_breaks `+where+` ORDER BY start_time`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var breaks []Break
	for rows.Next() {
		var b Break
		var kind, start string
		var end sql.NullString
		if err := rows.Scan(&b.ID, &b.SessionID, &kind, &start, &end); err != nil {
			return nil, err
		}
		b.Kind = BreakKind(kind)
		t, err := time.Parse(sessionTimeFormat, start)
		if err != nil {
			return nil, err
		}
		b.Start = t.In(d.Location())
		if end.Valid {
			if t, err = time.Parse(sessionTimeFormat, end.String); err != nil {
				return nil, err
			}
			local := t.In(d.Location())
			b.End = &local
		}
		breaks = append(breaks, b)
	}
	return breaks, rows.Err()
}
