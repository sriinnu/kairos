package storage

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// minIDPrefix is the shortest part of an ID that finds a session.
const minIDPrefix = 8

type WorkSession struct {
	ID           string     `json:"id"`
	Date         time.Time  `json:"date"`
	StartTime    time.Time  `json:"start_time"`
	EndTime      *time.Time `json:"end_time,omitempty"`
	BreakMinutes int        `json:"break_minutes"`
	Note         string     `json:"note,omitempty"`
	Project      string     `json:"project,omitempty"` // or client
}

// Label is the project and the note in one text.
func (s WorkSession) Label() string {
	if s.Project == "" || s.Note == "" {
		return s.Project + s.Note
	}
	return s.Project + ": " + s.Note
}

type DailySummary struct {
	Date         time.Time `json:"date"`
	TotalHours   float64   `json:"total_hours"`
	SessionCount int       `json:"session_count"`
}

type WeeklySummary struct {
	WeekStart  time.Time `json:"week_start"`
	WeekEnd    time.Time `json:"week_end"`
	TotalHours float64   `json:"total_hours"`
	GoalHours  float64   `json:"goal_hours"`
	DaysWorked int       `json:"days_worked"`
}

type MonthlySummary struct {
	Month      time.Time `json:"month"`
	TotalHours float64   `json:"total_hours"`
	GoalHours  float64   `json:"goal_hours"`
	DaysWorked int       `json:"days_worked"`
	WeekCount  int       `json:"week_count"`
}

type Database struct {
	adjustLeave func([]LeaveEntry) ([]LeaveEntry, error)

	db  *sql.DB
	loc *time.Location
}

func New(path string, loc *time.Location) (*Database, error) {
	if loc == nil {
		loc = time.Local
	}
	// Pass the exact absolute path we validate to both SQLite drivers.
	if strings.Contains(path, "?") || strings.HasPrefix(path, "file:") {
		return nil, fmt.Errorf("expected a database filename, not a SQLite connection string")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := prepareDatabase(path); err != nil {
		return nil, fmt.Errorf("cannot protect Kairos data: %w", err)
	}

	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}

	database := &Database{db: db, loc: loc}
	if err := database.createTables(); err != nil {
		db.Close()
		return nil, err
	}

	return database, nil
}

func (d *Database) createTables() error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS work_sessions (
			id TEXT PRIMARY KEY,
			date TEXT NOT NULL,
			start_time TEXT NOT NULL,
			end_time TEXT,
			break_minutes INTEGER DEFAULT 0,
			note TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS daily_summary (
			date TEXT PRIMARY KEY,
			total_hours REAL,
			session_count INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS weekly_summary (
			week_start TEXT PRIMARY KEY,
			week_end TEXT,
			total_hours REAL,
			goal_hours REAL,
			days_worked INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS monthly_summary (
			month TEXT PRIMARY KEY,
			total_hours REAL,
			goal_hours REAL,
			days_worked INTEGER,
			week_count INTEGER
		)`,
		createLeaveTable,
		createChangesTable,
		createBreaksTable,
		createPlansTable,
		createPreferencesTable,
		createHolidaysTable,
		createDeletionsTable,
		`CREATE INDEX IF NOT EXISTS idx_leave_date ON leave_entries(date)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_date ON work_sessions(date)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_start ON work_sessions(start_time)`,
	}

	for _, query := range queries {
		if _, err := d.db.Exec(query); err != nil {
			return fmt.Errorf("failed to create table: %w", err)
		}
	}

	for _, added := range [][2]string{
		{"work_sessions", "project"}, {"leave_entries", "start_time"}, {"leave_entries", "end_time"},
	} {
		if err := d.addColumn(added[0], added[1]); err != nil {
			return fmt.Errorf("failed to add %s to %s: %w", added[1], added[0], err)
		}
	}
	return nil
}

func (d *Database) Close() error {
	return d.db.Close()
}

func (d *Database) Location() *time.Location {
	if d.loc != nil {
		return d.loc
	}
	return time.Local
}

// execer is the database or a transaction.
type execer interface {
	Exec(query string, args ...interface{}) (sql.Result, error)
}

func (d *Database) InsertSession(session *WorkSession) error {
	return insertSession(d.db, session)
}

func insertSession(db execer, session *WorkSession) error {
	if session.ID == "" {
		session.ID = uuid.New().String()
	}

	var endTimeStr interface{}
	if session.EndTime != nil {
		endTimeStr = session.EndTime.UTC().Format("2006-01-02T15:04:05")
	}
	dateValue := session.Date
	if !session.StartTime.IsZero() {
		dateValue = session.StartTime
	}

	_, err := db.Exec(
		`INSERT INTO work_sessions (id, date, start_time, end_time, break_minutes, note, project)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		session.ID,
		dateValue.UTC().Format("2006-01-02"),
		session.StartTime.UTC().Format("2006-01-02T15:04:05"),
		endTimeStr,
		session.BreakMinutes,
		session.Note,
		session.Project,
	)
	return err
}

func (d *Database) UpdateSession(session *WorkSession) error {
	return updateSession(d.db, session)
}

// UpdateSessions saves sessions that were changed by hand, or none of them if one
// fails.
func (d *Database) UpdateSessions(sessions []WorkSession) error {
	return d.inTransaction(func(tx *sql.Tx) error {
		for i := range sessions {
			if err := updateSession(tx, &sessions[i]); err != nil {
				return err
			}
			if sessions[i].EndTime == nil {
				continue // still running, so nothing recorded has been changed
			}
			if err := markSessionChanged(tx, sessions[i].ID, SessionEdited); err != nil {
				return err
			}
		}
		return nil
	})
}

func updateSession(db execer, session *WorkSession) error {
	var endTimeStr interface{}
	if session.EndTime != nil {
		endTimeStr = session.EndTime.UTC().Format("2006-01-02T15:04:05")
	}
	dateValue := session.Date
	if !session.StartTime.IsZero() {
		dateValue = session.StartTime
	}

	_, err := db.Exec(
		`UPDATE work_sessions SET date = ?, start_time = ?, end_time = ?, break_minutes = ?, note = ?, project = ? WHERE id = ?`,
		dateValue.UTC().Format("2006-01-02"),
		session.StartTime.UTC().Format("2006-01-02T15:04:05"),
		endTimeStr,
		session.BreakMinutes,
		session.Note,
		session.Project,
		session.ID,
	)
	return err
}

// GetSessionByID finds a session by its full ID or by the start of it, at least
// 8 characters as "kairos sessions" shows them.
func (d *Database) GetSessionByID(id string) (*WorkSession, error) {
	var session WorkSession
	var dateStr, startTimeStr, endTime sql.NullString

	// Try exact match first
	err := d.db.QueryRow(
		`SELECT id, date, start_time, end_time, break_minutes, note, project
		 FROM work_sessions WHERE id = ?`,
		id,
	).Scan(&session.ID, &dateStr, &startTimeStr, &endTime, &session.BreakMinutes, &session.Note, &session.Project)

	if err == sql.ErrNoRows {
		return d.getSessionByPrefix(id)
	}

	if err != nil {
		return nil, err
	}

	d.populateSessionTimes(&session, dateStr, startTimeStr, endTime)

	return &session, nil
}

func (d *Database) getSessionByPrefix(prefix string) (*WorkSession, error) {
	if len(prefix) < minIDPrefix {
		return nil, fmt.Errorf("no session has the ID %q. Use at least the %d characters that \"kairos sessions\" shows", prefix, minIDPrefix)
	}
	rows, err := d.db.Query(`SELECT id FROM work_sessions WHERE substr(id, 1, ?) = ? LIMIT 2`, len(prefix), strings.ToLower(prefix))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	switch len(ids) {
	case 0:
		return nil, fmt.Errorf("no session has the ID %q", prefix)
	case 1:
		return d.GetSessionByID(ids[0])
	}
	return nil, fmt.Errorf("more than one session has an ID that starts with %q; use the full ID", prefix)
}

func (d *Database) GetActiveSession() (*WorkSession, error) {
	var session WorkSession
	var dateStr, startTimeStr sql.NullString

	err := d.db.QueryRow(
		`SELECT id, date, start_time, break_minutes, note, project
		 FROM work_sessions WHERE end_time IS NULL ORDER BY start_time DESC LIMIT 1`,
	).Scan(&session.ID, &dateStr, &startTimeStr, &session.BreakMinutes, &session.Note, &session.Project)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	d.populateSessionTimes(&session, dateStr, startTimeStr, sql.NullString{})

	return &session, nil
}

func (d *Database) GetSessionsInRange(start, end time.Time) ([]WorkSession, error) {
	rangeStart, rangeEnd := d.normalizeRange(start, end)
	rows, err := d.db.Query(
		`SELECT id, date, start_time, end_time, break_minutes, note, project
		 FROM work_sessions WHERE start_time <= ? AND (end_time IS NULL OR end_time >= ?)
		 ORDER BY start_time ASC`,
		rangeEnd.Format("2006-01-02T15:04:05"),
		rangeStart.Format("2006-01-02T15:04:05"),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []WorkSession
	for rows.Next() {
		var session WorkSession
		var dateStr, startTimeStr, endTime sql.NullString

		if err := rows.Scan(&session.ID, &dateStr, &startTimeStr, &endTime, &session.BreakMinutes, &session.Note, &session.Project); err != nil {
			return nil, err
		}

		d.populateSessionTimes(&session, dateStr, startTimeStr, endTime)

		sessions = append(sessions, session)
	}

	return sessions, rows.Err()
}

func (d *Database) GetTodaySessions() ([]WorkSession, error) {
	now := time.Now().In(d.Location())
	return d.GetSessionsInRange(now, now)
}

func (d *Database) DeleteSession(id string) error {
	if _, err := d.db.Exec("DELETE FROM work_sessions WHERE id = ?", id); err != nil {
		return err
	}
	return d.deleteOrphanBreaks()
}

// DeleteSessions removes sessions with their breaks, or none of them if it fails.
func (d *Database) DeleteSessions(ids []string) error {
	return d.DeleteImport(ids, nil, nil)
}

// GetOldestSessionDate returns the date of the oldest session
func (d *Database) GetOldestSessionDate() (*time.Time, error) {
	var dateStr sql.NullString
	err := d.db.QueryRow("SELECT MIN(start_time) FROM work_sessions").Scan(&dateStr)
	if err != nil {
		return nil, err
	}
	if !dateStr.Valid {
		return nil, nil
	}
	t, err := time.ParseInLocation("2006-01-02T15:04:05", dateStr.String, time.UTC)
	if err != nil {
		return nil, err
	}
	local := t.In(d.Location())
	return &local, nil
}

func (d *Database) normalizeRange(start, end time.Time) (time.Time, time.Time) {
	loc := d.Location()
	rangeStart := start.In(loc)
	rangeEnd := end.In(loc)
	rangeStart = time.Date(rangeStart.Year(), rangeStart.Month(), rangeStart.Day(), 0, 0, 0, 0, loc)
	rangeEnd = time.Date(rangeEnd.Year(), rangeEnd.Month(), rangeEnd.Day(), 23, 59, 59, 0, loc)
	return rangeStart.UTC(), rangeEnd.UTC()
}

func (d *Database) populateSessionTimes(session *WorkSession, dateStr, startTimeStr, endTime sql.NullString) {
	loc := d.Location()
	if startTimeStr.Valid {
		t, _ := time.ParseInLocation("2006-01-02T15:04:05", startTimeStr.String, time.UTC)
		localStart := t.In(loc)
		session.StartTime = localStart
		session.Date = time.Date(localStart.Year(), localStart.Month(), localStart.Day(), 0, 0, 0, 0, loc)
	}
	if endTime.Valid {
		t, _ := time.ParseInLocation("2006-01-02T15:04:05", endTime.String, time.UTC)
		localEnd := t.In(loc)
		session.EndTime = &localEnd
	}
	if session.Date.IsZero() && dateStr.Valid {
		t, _ := time.ParseInLocation("2006-01-02", dateStr.String, loc)
		session.Date = t
	}
}

// Exec executes a raw SQL query (for MCP tools)
func (d *Database) Exec(query string, args ...interface{}) error {
	_, err := d.db.Exec(query, args...)
	return err
}

// Query executes a raw SQL query and returns rows
func (d *Database) Query(query string, args ...interface{}) (*sql.Rows, error) {
	return d.db.Query(query, args...)
}

// QueryRow executes a raw SQL query and returns a single row
func (d *Database) QueryRow(query string, args ...interface{}) *sql.Row {
	return d.db.QueryRow(query, args...)
}
