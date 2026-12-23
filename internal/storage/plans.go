package storage

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/kairos/internal/work"
)

const dayFormat = "2006-01-02"

// createPlansTable keeps the hours that were planned before a change, so that
// earlier days are still measured against the plan they had. The current plan is
// in the config file.
const createPlansTable = `CREATE TABLE IF NOT EXISTS past_plans (
	until_date TEXT PRIMARY KEY,
	plan TEXT NOT NULL
)`

// createPreferencesTable holds choices that belong to the recorded hours, as JSON.
const createPreferencesTable = `CREATE TABLE IF NOT EXISTS preferences (
	name TEXT PRIMARY KEY,
	value TEXT NOT NULL
)`

// PastPlan was in effect on the days before Until.
type PastPlan struct {
	Until time.Time
	Plan  work.Schedule
}

// GetPastPlans returns the plans that were replaced, oldest first.
func (d *Database) GetPastPlans() ([]PastPlan, error) {
	rows, err := d.db.Query(`SELECT until_date, plan FROM past_plans ORDER BY until_date`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var plans []PastPlan
	for rows.Next() {
		var until, plan string
		if err := rows.Scan(&until, &plan); err != nil {
			return nil, err
		}
		var p PastPlan
		if p.Until, err = time.ParseInLocation(dayFormat, until, d.Location()); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(plan), &p.Plan); err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, rows.Err()
}

// ReplacePlansFrom records that a new plan starts on from. Changes planned for
// that day or later are dropped. A nil old plan means that nothing changed.
func (d *Database) ReplacePlansFrom(from time.Time, old *work.Schedule) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM past_plans WHERE until_date >= ?`, from.Format(dayFormat)); err != nil {
		return err
	}
	if old != nil {
		plan, err := json.Marshal(old)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO past_plans (until_date, plan) VALUES (?, ?)`, from.Format(dayFormat), string(plan)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetPreference reads a preference into value and reports whether it was set.
func (d *Database) GetPreference(name string, value interface{}) (bool, error) {
	var text string
	err := d.db.QueryRow(`SELECT value FROM preferences WHERE name = ?`, name).Scan(&text)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(text), value)
}

func (d *Database) SetPreference(name string, value interface{}) error {
	text, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = d.db.Exec(`INSERT OR REPLACE INTO preferences (name, value) VALUES (?, ?)`, name, string(text))
	return err
}
