package storage

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/kairos/internal/work"
)

// Snapshot is everything in the database, as it is stored. A new table or column
// has to be added here too, or it won't come along to another computer.
type Snapshot struct {
	Sessions    []SessionRow               `json:"sessions"`
	Leave       []LeaveRow                 `json:"leave"`
	Holidays    []HolidayRow               `json:"holidays"`
	PastPlans   []PlanRow                  `json:"pastPlans"`
	Preferences map[string]json.RawMessage `json:"preferences"`
	Memories    []MemoryRow                `json:"memories,omitempty"`
}

// SessionRow is a session with its breaks. Times are UTC, as YYYY-MM-DDTHH:MM:SS.
type SessionRow struct {
	ID           string     `json:"id"`
	Start        string     `json:"start"`
	End          string     `json:"end,omitempty"` // empty while it is running
	BreakMinutes int        `json:"breakMinutes"`
	Note         string     `json:"note,omitempty"`
	Project      string     `json:"project,omitempty"`
	Breaks       []BreakRow `json:"breaks,omitempty"`
	// Change and ChangedAt are set if it was added or edited by hand.
	Change    SessionChange `json:"change,omitempty"`
	ChangedAt string        `json:"changedAt,omitempty"`
}

type BreakRow struct {
	ID    string    `json:"id"`
	Kind  BreakKind `json:"kind"`
	Start string    `json:"start"`
	End   string    `json:"end,omitempty"`
}

type LeaveRow struct {
	ID        string `json:"id"`
	Date      string `json:"date"`
	Type      string `json:"type"`
	Minutes   int    `json:"minutes"`
	FullDay   bool   `json:"fullDay"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"createdAt"`
	Start     string `json:"start,omitempty"`
	End       string `json:"end,omitempty"`
}

type HolidayRow struct {
	Date   string  `json:"date"`
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	Off    float64 `json:"off"`
	Yearly bool    `json:"yearly"`
}

type PlanRow struct {
	Until string        `json:"until"`
	Plan  work.Schedule `json:"plan"`
}

// MemoryRow is something an AI assistant was asked to remember.
type MemoryRow struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	Category  string `json:"category,omitempty"`
	Tags      string `json:"tags,omitempty"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// createMemoriesTable is the same as in the mcp package, which creates the table
// when it is first used.
const createMemoriesTable = `CREATE TABLE IF NOT EXISTS memories (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	key TEXT NOT NULL UNIQUE,
	value TEXT NOT NULL,
	category TEXT,
	tags TEXT,
	created_at TEXT,
	updated_at TEXT
)`

// Times returns the start, and the end or nil while the session is running.
func (r SessionRow) Times() (start time.Time, end *time.Time, err error) {
	if start, err = time.Parse(sessionTimeFormat, r.Start); err != nil || r.End == "" {
		return start, nil, err
	}
	t, err := time.Parse(sessionTimeFormat, r.End)
	return start, &t, err
}

// Check finds entries that Kairos couldn't read once they are in the database.
func (s *Snapshot) Check() error {
	ids := make(map[string]bool)
	once := func(kind, id string) error {
		if key := kind + " " + id; id == "" || ids[key] {
			return fmt.Errorf("a %s is there twice or has no name: %q", kind, id)
		} else {
			ids[key] = true
		}
		return nil
	}
	day := func(date string) error {
		_, err := time.Parse(dayFormat, date)
		return err
	}
	for _, r := range s.Sessions {
		if err := work.CheckProject(r.Project); err != nil {
			return err
		}
		if err := once("session", r.ID); err != nil {
			return err
		}
		if _, _, err := r.Times(); err != nil {
			return err
		}
		for _, b := range r.Breaks {
			if err := once("break", b.ID); err != nil {
				return err
			}
			if _, _, err := (SessionRow{Start: b.Start, End: b.End}).Times(); err != nil {
				return err
			}
		}
	}
	for _, r := range s.Leave {
		if err := once("leave", r.ID); err != nil {
			return err
		}
		if err := day(r.Date); err != nil {
			return err
		}
		if r.Type == "" {
			return fmt.Errorf("leave on %s has no type", r.Date)
		}
		if r.Start != "" || r.End != "" {
			if _, _, err := work.ClockSpan(r.Start, r.End); err != nil {
				return fmt.Errorf("leave on %s: %w", r.Date, err)
			}
		}
	}
	for _, r := range s.Holidays {
		if err := once("holiday", r.Date); err != nil {
			return err
		}
		if err := day(r.Date); err != nil {
			return err
		}
	}
	for _, r := range s.PastPlans {
		if err := once("plan", r.Until); err != nil {
			return err
		}
		if err := day(r.Until); err != nil {
			return err
		}
	}
	for _, r := range s.Memories {
		if err := once("memory", r.Key); err != nil {
			return err
		}
	}
	return nil
}

// Snapshot reads everything at one moment, also while another Kairos is writing.
func (d *Database) Snapshot() (*Snapshot, error) {
	var s *Snapshot
	err := d.inTransaction(func(tx *sql.Tx) (err error) {
		s, err = readSnapshot(tx)
		return err
	})
	return s, err
}

// ChangeAll replaces everything with what change makes of it, or nothing if that
// or the last step fails.
func (d *Database) ChangeAll(change func(now *Snapshot) (*Snapshot, error), last func() error) error {
	return d.inTransaction(func(tx *sql.Tx) error {
		now, err := readSnapshot(tx)
		if err != nil {
			return err
		}
		next, err := change(now)
		if err != nil {
			return err
		}
		if err := writeSnapshot(tx, next); err != nil {
			return err
		}
		return last()
	})
}

func readSnapshot(tx *sql.Tx) (*Snapshot, error) {
	s := &Snapshot{
		Sessions: []SessionRow{}, Leave: []LeaveRow{}, Holidays: []HolidayRow{}, PastPlans: []PlanRow{},
		Preferences: map[string]json.RawMessage{},
	}
	index := make(map[string]int)
	err := each(tx, `SELECT s.id, s.start_time, COALESCE(s.end_time, ''), COALESCE(s.break_minutes, 0),
		COALESCE(s.note, ''), COALESCE(s.project, ''), COALESCE(c.kind, ''), COALESCE(c.changed_at, '')
		FROM work_sessions s LEFT JOIN session_changes c ON c.session_id = s.id ORDER BY s.start_time, s.id`,
		func(scan func(...interface{}) error) error {
			var r SessionRow
			err := scan(&r.ID, &r.Start, &r.End, &r.BreakMinutes, &r.Note, &r.Project, &r.Change, &r.ChangedAt)
			index[r.ID] = len(s.Sessions)
			s.Sessions = append(s.Sessions, r)
			return err
		})
	if err != nil {
		return nil, err
	}
	err = each(tx, `SELECT session_id, id, kind, start_time, COALESCE(end_time, '') FROM session_breaks ORDER BY start_time, id`,
		func(scan func(...interface{}) error) error {
			var session string
			var r BreakRow
			err := scan(&session, &r.ID, &r.Kind, &r.Start, &r.End)
			if i, ok := index[session]; ok {
				s.Sessions[i].Breaks = append(s.Sessions[i].Breaks, r)
			}
			return err
		})
	if err != nil {
		return nil, err
	}
	err = each(tx, `SELECT id, date, type, minutes, full_day, note, created_at, start_time, end_time FROM leave_entries ORDER BY date, created_at, id`,
		func(scan func(...interface{}) error) error {
			var r LeaveRow
			err := scan(&r.ID, &r.Date, &r.Type, &r.Minutes, &r.FullDay, &r.Note, &r.CreatedAt, &r.Start, &r.End)
			s.Leave = append(s.Leave, r)
			return err
		})
	if err != nil {
		return nil, err
	}
	err = each(tx, `SELECT date, name, kind, off, yearly FROM holidays ORDER BY date`,
		func(scan func(...interface{}) error) error {
			var r HolidayRow
			err := scan(&r.Date, &r.Name, &r.Kind, &r.Off, &r.Yearly)
			s.Holidays = append(s.Holidays, r)
			return err
		})
	if err != nil {
		return nil, err
	}
	err = each(tx, `SELECT until_date, plan FROM past_plans ORDER BY until_date`,
		func(scan func(...interface{}) error) error {
			var r PlanRow
			var plan string
			if err := scan(&r.Until, &plan); err != nil {
				return err
			}
			err := json.Unmarshal([]byte(plan), &r.Plan)
			s.PastPlans = append(s.PastPlans, r)
			return err
		})
	if err != nil {
		return nil, err
	}
	err = each(tx, `SELECT name, value FROM preferences`,
		func(scan func(...interface{}) error) error {
			var name, value string
			err := scan(&name, &value)
			s.Preferences[name] = json.RawMessage(value)
			return err
		})
	if err != nil {
		return nil, err
	}

	var memories int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'memories'`).Scan(&memories); err != nil || memories == 0 {
		return s, err
	}
	err = each(tx, `SELECT key, value, COALESCE(category, ''), COALESCE(tags, ''), COALESCE(created_at, ''), COALESCE(updated_at, '')
		FROM memories ORDER BY id`,
		func(scan func(...interface{}) error) error {
			var r MemoryRow
			err := scan(&r.Key, &r.Value, &r.Category, &r.Tags, &r.CreatedAt, &r.UpdatedAt)
			s.Memories = append(s.Memories, r)
			return err
		})
	return s, err
}

func each(tx *sql.Tx, query string, row func(scan func(...interface{}) error) error) error {
	rows, err := tx.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := row(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

func writeSnapshot(tx *sql.Tx, s *Snapshot) error {
	if _, err := tx.Exec(createMemoriesTable); err != nil {
		return err
	}
	for _, table := range []string{
		"work_sessions", "session_breaks", "session_changes", "leave_entries", "holidays", "past_plans", "preferences", "memories", "deletions",
	} {
		if _, err := tx.Exec(`DELETE FROM ` + table); err != nil {
			return err
		}
	}
	var failed error
	insert := func(query string, args ...interface{}) {
		if failed == nil {
			_, failed = tx.Exec(query, args...)
		}
	}
	unlessEmpty := func(text string) interface{} {
		if text == "" {
			return nil
		}
		return text
	}
	for _, r := range s.Sessions {
		start, _, err := r.Times()
		if err != nil {
			return err
		}
		insert(`INSERT INTO work_sessions (id, date, start_time, end_time, break_minutes, note, project) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			r.ID, start.Format(dayFormat), r.Start, unlessEmpty(r.End), r.BreakMinutes, r.Note, r.Project)
		for _, b := range r.Breaks {
			insert(`INSERT INTO session_breaks (id, session_id, kind, start_time, end_time) VALUES (?, ?, ?, ?, ?)`,
				b.ID, r.ID, string(b.Kind), b.Start, unlessEmpty(b.End))
		}
		if r.Change != "" {
			insert(`INSERT INTO session_changes (session_id, kind, changed_at) VALUES (?, ?, ?)`, r.ID, string(r.Change), r.ChangedAt)
		}
	}
	for _, r := range s.Leave {
		insert(`INSERT INTO leave_entries (id, date, type, minutes, full_day, note, created_at, start_time, end_time) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, r.Date, r.Type, r.Minutes, r.FullDay, r.Note, r.CreatedAt, r.Start, r.End)
	}
	for _, r := range s.Holidays {
		insert(`INSERT INTO holidays (date, name, kind, off, yearly) VALUES (?, ?, ?, ?, ?)`, r.Date, r.Name, r.Kind, r.Off, r.Yearly)
	}
	for _, r := range s.PastPlans {
		plan, err := json.Marshal(r.Plan)
		if err != nil {
			return err
		}
		insert(`INSERT INTO past_plans (until_date, plan) VALUES (?, ?)`, r.Until, string(plan))
	}
	for name, value := range s.Preferences {
		insert(`INSERT INTO preferences (name, value) VALUES (?, ?)`, name, string(value))
	}
	for _, r := range s.Memories {
		insert(`INSERT INTO memories (key, value, category, tags, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			r.Key, r.Value, r.Category, r.Tags, r.CreatedAt, r.UpdatedAt)
	}
	return failed
}
