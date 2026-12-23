package storage

import "strings"

// addColumn gives databases from before a text column existed that column.
func (d *Database) addColumn(table, column string) error {
	var count int
	err := d.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&count)
	if err != nil || count > 0 {
		return err
	}
	_, err = d.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` TEXT NOT NULL DEFAULT ''`)
	if err != nil && strings.Contains(err.Error(), "duplicate column") {
		return nil // another Kairos was faster
	}
	return err
}

// Projects lists every project or client, the one worked on last first.
func (d *Database) Projects() ([]string, error) {
	rows, err := d.db.Query(
		`SELECT project FROM work_sessions WHERE project != '' GROUP BY project ORDER BY MAX(start_time) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	projects := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		projects = append(projects, name)
	}
	return projects, rows.Err()
}

func (d *Database) SetProject(sessionID, project string) error {
	_, err := d.db.Exec(`UPDATE work_sessions SET project = ? WHERE id = ?`, project, sessionID)
	return err
}

// RenameProject changes the name on every session. A name that is already used
// puts both together.
func (d *Database) RenameProject(from, to string) error {
	_, err := d.db.Exec(`UPDATE work_sessions SET project = ? WHERE project = ?`, to, from)
	return err
}
