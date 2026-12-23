package storage

import "time"

// SessionChange says how a session differs from what the clock recorded.
type SessionChange string

const (
	SessionAdded  SessionChange = "added"  // entered afterwards, never clocked
	SessionEdited SessionChange = "edited" // clocked, then changed
)

const createChangesTable = `CREATE TABLE IF NOT EXISTS session_changes (
	session_id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	changed_at TEXT NOT NULL
)`

// MarkSessionChanged records that a session was added or edited by hand. A
// session that was added stays "added" when it is edited later.
func (d *Database) MarkSessionChanged(id string, kind SessionChange) error {
	return markSessionChanged(d.db, id, kind)
}

func markSessionChanged(db execer, id string, kind SessionChange) error {
	_, err := db.Exec(
		`INSERT INTO session_changes (session_id, kind, changed_at) VALUES (?, ?, ?)
		 ON CONFLICT(session_id) DO UPDATE SET changed_at = excluded.changed_at`,
		id, string(kind), time.Now().UTC().Format("2006-01-02T15:04:05"))
	return err
}

// GetSessionChanges returns every session changed by hand, by session ID.
func (d *Database) GetSessionChanges() (map[string]SessionChange, error) {
	rows, err := d.db.Query(`SELECT session_id, kind FROM session_changes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	changes := make(map[string]SessionChange)
	for rows.Next() {
		var id, kind string
		if err := rows.Scan(&id, &kind); err != nil {
			return nil, err
		}
		changes[id] = SessionChange(kind)
	}
	return changes, rows.Err()
}
