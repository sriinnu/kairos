package storage

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// createDeletionsTable keeps what the last deletions took away, to undo them.
const createDeletionsTable = `CREATE TABLE IF NOT EXISTS deletions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	changes TEXT NOT NULL
)`

// keptDeletions can be undone. Older ones are only in the daily backups.
const keptDeletions = 10

// undoTables are the tables that a deletion can change, with their keys.
var undoTables = []struct{ name, key string }{
	{"work_sessions", "id"},
	{"session_breaks", "id"},
	{"session_changes", "session_id"},
	{"leave_entries", "id"},
	{"holidays", "date"},
	{"preferences", "name"},
}

// rowChange is one row before and after a deletion. A row that was deleted has no
// After, and one that was added has no Before.
type rowChange struct {
	Table  string          `json:"table"`
	Key    string          `json:"key"`
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}

// Restored says what an undo brought back.
type Restored struct {
	Sessions, Breaks, Leave, Holidays int
}

// Deleting runs a deletion and remembers what it changed. The ID is for
// UndoDeletion, and 0 if nothing changed.
func (d *Database) Deleting(run func() error) (id int64, err error) {
	before, err := d.undoRows()
	if err != nil {
		return 0, err
	}
	if err := run(); err != nil {
		return 0, err
	}
	after, err := d.undoRows()
	if err != nil {
		return 0, err
	}
	var changes []rowChange
	for _, table := range undoTables {
		was, is := before[table.name], after[table.name]
		for key, row := range was {
			if !bytes.Equal(row, is[key]) {
				changes = append(changes, rowChange{Table: table.name, Key: key, Before: row, After: is[key]})
			}
		}
		for key, row := range is {
			if was[key] == nil {
				changes = append(changes, rowChange{Table: table.name, Key: key, After: row})
			}
		}
	}
	if len(changes) == 0 {
		return 0, nil
	}
	text, err := json.Marshal(changes)
	if err != nil {
		return 0, err
	}
	result, err := d.db.Exec(`INSERT INTO deletions (changes) VALUES (?)`, string(text))
	if err != nil {
		return 0, err
	}
	if id, err = result.LastInsertId(); err != nil {
		return 0, err
	}
	_, err = d.db.Exec(`DELETE FROM deletions WHERE id <= ?`, id-keptDeletions)
	return id, err
}

// UndoDeletion puts back what a deletion took away; 0 is the last one. It changes
// nothing if something else was recorded in that place since then.
func (d *Database) UndoDeletion(id int64) (restored Restored, err error) {
	err = d.inTransaction(func(tx *sql.Tx) error {
		var text string
		err := tx.QueryRow(`SELECT id, changes FROM deletions WHERE id = ? OR ? = 0 ORDER BY id DESC LIMIT 1`, id, id).Scan(&id, &text)
		if err == sql.ErrNoRows {
			return fmt.Errorf("there is nothing to undo")
		}
		if err != nil {
			return err
		}
		var changes []rowChange
		if err := json.Unmarshal([]byte(text), &changes); err != nil {
			return err
		}
		for _, c := range changes {
			if err := undoChange(tx, c); err != nil {
				return err
			}
			if c.After == nil {
				switch c.Table {
				case "work_sessions":
					restored.Sessions++
				case "session_breaks":
					restored.Breaks++
				case "leave_entries":
					restored.Leave++
				case "holidays":
					restored.Holidays++
				}
			}
		}
		// Only now, because rows that came back together may touch each other.
		for _, c := range changes {
			if c.After == nil {
				if err := checkRoom(tx, c); err != nil {
					return err
				}
			}
		}
		_, err = tx.Exec(`DELETE FROM deletions WHERE id = ?`, id)
		return err
	})
	if err != nil {
		return Restored{}, err
	}
	return restored, nil
}

func undoChange(tx *sql.Tx, c rowChange) error {
	key := ""
	for _, table := range undoTables {
		if table.name == c.Table {
			key = table.key
		}
	}
	if key == "" {
		return fmt.Errorf("unknown table %q", c.Table)
	}
	now, err := readRows(tx, c.Table, key, `WHERE `+key+` = ?`, c.Key)
	if err != nil {
		return err
	}
	if !bytes.Equal(now[c.Key], c.After) {
		return fmt.Errorf("this was changed again since then, so it can't be undone")
	}
	if _, err := tx.Exec(`DELETE FROM `+c.Table+` WHERE `+key+` = ?`, c.Key); err != nil || c.Before == nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(c.Before))
	decoder.UseNumber()
	var row map[string]interface{}
	if err := decoder.Decode(&row); err != nil {
		return err
	}
	var columns []string
	var values []interface{}
	for column, value := range row {
		if number, ok := value.(json.Number); ok {
			value = number.String() // the column turns it into a number again
		}
		columns = append(columns, column)
		values = append(values, value)
	}
	places := strings.TrimSuffix(strings.Repeat("?,", len(values)), ",")
	_, err = tx.Exec(fmt.Sprintf(`INSERT INTO %s (%s) VALUES (%s)`, c.Table, strings.Join(columns, ", "), places), values...)
	return err
}

// checkRoom refuses to bring back an entry where there is another one by now.
func checkRoom(tx *sql.Tx, c rowChange) error {
	var query string
	switch c.Table {
	case "work_sessions":
		query = `SELECT COUNT(*) FROM work_sessions a JOIN work_sessions b ON a.id <> b.id
			AND a.start_time < COALESCE(b.end_time, '9999') AND b.start_time < COALESCE(a.end_time, '9999') WHERE a.id = ?`
	case "leave_entries":
		query = `SELECT COUNT(*) FROM leave_entries a JOIN leave_entries b ON a.id <> b.id AND a.date = b.date
			AND (a.full_day OR b.full_day) WHERE a.id = ?`
	case "session_breaks":
		query = `SELECT COUNT(*) FROM session_breaks a JOIN session_breaks b ON a.id <> b.id AND a.session_id = b.session_id
			AND a.start_time < COALESCE(b.end_time, '9999') AND b.start_time < COALESCE(a.end_time, '9999') WHERE a.id = ?`
	default:
		return nil
	}
	var others int
	if err := tx.QueryRow(query, c.Key).Scan(&others); err != nil {
		return err
	}
	if others > 0 {
		return fmt.Errorf("there is another entry at that time now, so it can't be undone")
	}
	return nil
}

func (d *Database) undoRows() (map[string]map[string]json.RawMessage, error) {
	all := make(map[string]map[string]json.RawMessage)
	for _, table := range undoTables {
		rows, err := readRows(d.db, table.name, table.key, "")
		if err != nil {
			return nil, err
		}
		all[table.name] = rows
	}
	return all, nil
}

type querier interface {
	Query(query string, args ...interface{}) (*sql.Rows, error)
}

// readRows returns whole rows as JSON, by their key.
func readRows(db querier, table, key, where string, args ...interface{}) (map[string]json.RawMessage, error) {
	rows, err := db.Query(`SELECT * FROM `+table+` `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := make(map[string]json.RawMessage)
	for rows.Next() {
		values := make([]interface{}, len(columns))
		targets := make([]interface{}, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}
		row := make(map[string]interface{}, len(columns))
		for i, column := range columns {
			switch value := values[i].(type) {
			case []byte:
				row[column] = string(value)
			case time.Time:
				return nil, fmt.Errorf("unexpected time in %s.%s", table, column)
			default:
				row[column] = value
			}
		}
		text, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		result[fmt.Sprint(row[key])] = text
	}
	return result, rows.Err()
}
