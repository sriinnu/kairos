package browser

import (
	"fmt"
	"sort"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// Import is entries read from a timesheet, after the person has checked them.
type Import struct {
	Work     []ImportWork    `json:"work"`
	Leave    []ImportLeave   `json:"leave"`
	Holidays []ImportHoliday `json:"holidays"`
}

type ImportWork struct {
	Date         string `json:"date"`
	Start        string `json:"start"`
	End          string `json:"end"`
	NextDay      bool   `json:"nextDay"`
	LunchMinutes int    `json:"lunchMinutes"`
	Note         string `json:"note"`
}

// ImportLeave is leave on one day. Zero minutes means the full day.
type ImportLeave struct {
	Date    string `json:"date"`
	Type    string `json:"type"`
	Minutes int    `json:"minutes"`
	Note    string `json:"note"`
	Start   string `json:"start"` // optional
	End     string `json:"end"`
}

type ImportHoliday struct {
	Date string `json:"date"`
	Name string `json:"name"`
}

// Imported is what an import added, to undo it.
type Imported struct {
	Sessions []string `json:"sessions"`
	Leave    []string `json:"leave"`
	Holidays []string `json:"holidays"`
}

// Import saves all entries, or none if one of them can't be right or would count
// hours twice. Planned hours are those of each day, not today's.
func (s *Service) Import(in Import) (*Imported, error) {
	entries := &storage.Import{Holidays: make(map[string]string)}
	for _, w := range in.Work {
		session, err := s.importWork(w)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", w.Date, err)
		}
		entries.Sessions = append(entries.Sessions, *session)
	}
	sort.Slice(entries.Sessions, func(i, j int) bool {
		return entries.Sessions[i].StartTime.Before(entries.Sessions[j].StartTime)
	})
	for i := 1; i < len(entries.Sessions); i++ {
		before, session := entries.Sessions[i-1], entries.Sessions[i]
		if session.StartTime.Before(*before.EndTime) {
			return nil, fmt.Errorf("%s: the times from %s and %s overlap",
				dayKey(session.StartTime), before.StartTime.Format("15:04"), session.StartTime.Format("15:04"))
		}
	}

	for _, l := range in.Leave {
		entry, err := s.importLeave(l)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", l.Date, err)
		}
		entries.Leave = append(entries.Leave, *entry)
	}
	for _, h := range in.Holidays {
		day, err := s.parseDate(h.Date)
		if err != nil {
			return nil, err
		}
		entries.Holidays[dayKey(day)] = h.Name
	}

	if err := s.db.SaveImport(entries); err != nil {
		return nil, err
	}
	result := &Imported{Sessions: []string{}, Leave: []string{}, Holidays: []string{}}
	for _, session := range entries.Sessions {
		result.Sessions = append(result.Sessions, session.ID)
	}
	for _, entry := range entries.Leave {
		result.Leave = append(result.Leave, entry.ID)
	}
	for date := range entries.Holidays {
		result.Holidays = append(result.Holidays, date)
	}
	return result, nil
}

// UndoImport removes what an import added.
func (s *Service) UndoImport(added Imported) error {
	return s.db.DeleteImport(added.Sessions, added.Leave, added.Holidays)
}

func (s *Service) importWork(w ImportWork) (*storage.WorkSession, error) {
	day, err := s.parseDate(w.Date)
	if err != nil {
		return nil, err
	}
	start, err := timeOn(day, w.Start)
	if err != nil {
		return nil, err
	}
	end, err := timeOn(day, w.End)
	if err != nil {
		return nil, err
	}
	if w.NextDay {
		end = end.AddDate(0, 0, 1)
	}
	switch {
	case !end.After(start):
		return nil, fmt.Errorf("the end time must be after the start time")
	case end.Sub(start) > 24*time.Hour:
		return nil, fmt.Errorf("one entry can't be longer than 24 hours")
	case end.After(s.now()):
		return nil, fmt.Errorf("the end time is still to come")
	case w.LunchMinutes < 0 || time.Duration(w.LunchMinutes)*time.Minute > end.Sub(start):
		return nil, fmt.Errorf("lunch can't be longer than the time at work")
	}
	if err := s.checkOverlap("", start, end); err != nil {
		return nil, err
	}
	return &storage.WorkSession{Date: start, StartTime: start, EndTime: &end, BreakMinutes: w.LunchMinutes, Note: w.Note}, nil
}

func (s *Service) importLeave(l ImportLeave) (*storage.LeaveEntry, error) {
	day, err := s.parseDate(l.Date)
	if err != nil {
		return nil, err
	}
	leaveType, err := work.ParseLeaveType(l.Type)
	if err != nil {
		return nil, err
	}
	planned := s.tracker.FullDayMinutes(day)
	minutes := l.Minutes
	if minutes == 0 {
		minutes = planned
	}
	if minutes <= 0 || minutes > 24*60 {
		return nil, fmt.Errorf("leave needs a length, because no hours are planned that day")
	}
	existing, err := s.db.GetBookedLeave(day, day)
	if err != nil {
		return nil, err
	}
	if len(existing) > 0 {
		return nil, fmt.Errorf("there is leave on that day already")
	}
	entry := &storage.LeaveEntry{Date: day, Type: leaveType, Minutes: minutes, FullDay: minutes == planned, Note: l.Note}
	if !entry.FullDay && (l.Start != "" || l.End != "") {
		if _, _, err := work.ClockSpan(l.Start, l.End); err != nil {
			return nil, err
		}
		entry.Start, entry.End = l.Start, l.End
	}
	return entry, nil
}

// AddLeaveTimes adds the clock times from a timesheet to leave that was imported
// without them, and nothing else. It saves a backup first and returns its path.
func (s *Service) AddLeaveTimes(times []storage.LeaveTimes) (string, error) {
	if len(times) == 0 {
		return "", fmt.Errorf("there are no times to add")
	}
	for _, t := range times {
		if _, _, err := work.ClockSpan(t.Start, t.End); err != nil {
			return "", err
		}
	}
	if s.backups == nil {
		return "", fmt.Errorf("there is no place for a backup, so nothing was changed")
	}
	copied, err := s.backups.Before("leave-times", s.now())
	if err != nil {
		return "", err
	}
	return copied, s.db.AddLeaveTimes(times)
}
