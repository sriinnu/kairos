package browser

import (
	"fmt"
	"time"

	"github.com/kairos/internal/report"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// Day lists one day's entries for viewing and correcting, and the week around it.
type Day struct {
	Date          string    `json:"date"`
	Label         string    `json:"label"`
	WorkedSeconds int64     `json:"workedSeconds"`
	Sessions      []Session `json:"sessions"`
	Leave         []Leave   `json:"leave"`
	Week          []WeekDay `json:"week"`
	WeekLabel     string    `json:"weekLabel"`
	WeekPlan      *WeekPlan `json:"weekPlan"`
	// LunchMinutes is the usual lunch, to fill in for a missed session.
	LunchMinutes int `json:"lunchMinutes"`
}

// WeekDay is one bar of the week chart.
type WeekDay struct {
	Date          string `json:"date"`
	WorkedSeconds int64  `json:"workedSeconds"`
	LeaveSeconds  int64  `json:"leaveSeconds"`
	TargetSeconds int64  `json:"targetSeconds"`
	// Holiday is missing on other days.
	Holiday *Holiday `json:"holiday,omitempty"`
}

// Break is lunch or another break during a session. End is empty while it lasts.
type Break struct {
	ID      string            `json:"id"`
	Kind    storage.BreakKind `json:"kind"`
	Start   string            `json:"start"`
	End     string            `json:"end"`
	Minutes int               `json:"minutes"`
}

// Leave is vacation, sick leave or time off on one day.
type Leave struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	Seconds int64  `json:"seconds"` // used, without the part that was worked instead
	// BookedSeconds is what was entered.
	BookedSeconds int64 `json:"bookedSeconds"`
	// Fixed leave stays, whatever else is worked that day.
	Fixed   bool   `json:"fixed"`
	FullDay bool   `json:"fullDay"`
	Note    string `json:"note"`
	// Start and End are HH:MM, or left out when they aren't known.
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
}

// NewLeave is leave to add, from the request's date until Until. Zero hours
// means full days, or the time between Start and End without lunch.
type NewLeave struct {
	Type  string  `json:"type"`
	Until string  `json:"until"`
	Hours float64 `json:"hours"`
	Note  string  `json:"note"`
	Start string  `json:"start"` // optional, for part of one day
	End   string  `json:"end"`
}

// Session is one session as the popup edits it. End is empty while it runs.
type Session struct {
	ID           string                `json:"id"`
	Start        string                `json:"start"`
	End          string                `json:"end"`
	NextDay      bool                  `json:"nextDay"` // it ended the day after
	LunchMinutes int                   `json:"lunchMinutes"`
	Note         string                `json:"note"`
	Change       storage.SessionChange `json:"change,omitempty"`
	Breaks       []Break               `json:"breaks"`
	BreakMinutes int                   `json:"breakMinutes"` // without lunch
	// WorkedSeconds is without lunch and breaks, and 0 while the session runs.
	WorkedSeconds int64 `json:"workedSeconds"`
	// Project is left as it is when a request has none.
	Project *string `json:"project"`
}

// Row is one line of totals.
type Row struct {
	Label         string `json:"label"`
	Days          int    `json:"days"` // with work
	WorkedSeconds int64  `json:"workedSeconds"`
	LunchSeconds  int64  `json:"lunchSeconds"`
	BreakSeconds  int64  `json:"breakSeconds"` // without lunch
	LeaveSeconds  int64  `json:"leaveSeconds"`
}

// Report is the totals of a week, month or year, with the file to save.
type Report struct {
	Label    string `json:"label"`
	Previous string `json:"previous"` // a date in the period before
	Next     string `json:"next"`     // a date in the period after
	Total    Row    `json:"total"`
	Leave    []Row  `json:"leave"`
	Rows     []Row  `json:"rows"`
	Projects []Row  `json:"projects"` // empty if none was used
	// WeekPlan is only there for a week.
	WeekPlan *WeekPlan `json:"weekPlan,omitempty"`
	Running  bool      `json:"running"` // a session in the period is still open
	// Overtime is missing when no day of the period counts for the balance yet.
	Overtime *Overtime `json:"overtime,omitempty"`
	Holidays []Holiday `json:"holidays"`
	FileName string    `json:"fileName"`
	Markdown string    `json:"markdown"`
}

func (s *Service) Day(date string) (*Day, error) {
	day, err := s.parseDate(date)
	if err != nil {
		return nil, err
	}
	r, err := report.Build(s.db, day, day)
	if err != nil {
		return nil, err
	}
	week, weekDays, err := s.week(day)
	if err != nil {
		return nil, err
	}
	result := &Day{
		Date:          dayKey(day),
		Label:         day.Format("Monday 2 January"),
		WorkedSeconds: int64(r.Total().Worked.Seconds()),
		Sessions:      sessionsOf(r),
		Leave:         []Leave{},
		Week:          weekDays,
		WeekLabel:     report.Span(week.From, week.To),
		LunchMinutes:  s.tracker.PlanOn(day).LunchFor(day),
	}
	for _, e := range r.Leave {
		result.Leave = append(result.Leave, leaveOf(e))
	}
	if result.WeekPlan, err = s.weekPlan(day); err != nil {
		return nil, err
	}
	// Lunch was already taken off if the day has other work.
	if len(r.Sessions) > 0 || r.Open != nil {
		result.LunchMinutes = 0
	}
	return result, nil
}

// week totals the days of the week that day is in.
func (s *Service) week(day time.Time) (*report.Report, []WeekDay, error) {
	monday := report.WeekStart(day)
	r, err := report.Build(s.db, monday, monday.AddDate(0, 0, 6))
	if err != nil {
		return nil, nil, err
	}
	totals := make(map[string]report.Total)
	for _, t := range r.ByDay() {
		totals[t.Label] = t
	}
	var days []WeekDay
	for i := 0; i < 7; i++ {
		date := monday.AddDate(0, 0, i)
		t := totals[report.DayLabel(date)]
		days = append(days, WeekDay{
			Date: dayKey(date), WorkedSeconds: int64(t.Worked.Seconds()), LeaveSeconds: int64(t.Leave.Seconds()),
			TargetSeconds: int64(s.tracker.PlannedMinutes(date)) * 60,
			Holiday:       holidayOf(s.tracker.HolidayOn(date)),
		})
	}
	return r, days, nil
}

// sessionsOf lists a report's sessions as the popup shows them, with the
// running one last.
func sessionsOf(r *report.Report) []Session {
	sessions := r.Sessions
	if r.Open != nil {
		sessions = append(sessions, *r.Open)
	}
	entries := []Session{}
	for _, session := range sessions {
		project := session.Project
		lunch, breaks := r.TimeOff(session)
		entry := Session{
			ID:           session.ID,
			Start:        session.StartTime.Format("15:04"),
			LunchMinutes: int(lunch.Minutes()),
			BreakMinutes: int(breaks.Minutes()),
			Breaks:       breaksOf(r.Breaks[session.ID]),
			Note:         session.Note,
			Project:      &project,
			Change:       r.Changes[session.ID],
		}
		if session.EndTime != nil {
			entry.WorkedSeconds = int64(report.Worked(session).Seconds())
			entry.End = session.EndTime.Format("15:04")
			entry.NextDay = dayKey(*session.EndTime) != dayKey(session.StartTime)
		}
		entries = append(entries, entry)
	}
	return entries
}

func breaksOf(breaks []storage.Break) []Break {
	result := []Break{}
	for _, b := range breaks {
		entry := Break{ID: b.ID, Kind: b.Kind, Start: b.Start.Format("15:04"), Minutes: b.Minutes()}
		if b.End != nil {
			entry.End = b.End.Format("15:04")
		}
		result = append(result, entry)
	}
	return result
}

// AddBreak records a break or lunch that wasn't clocked. In a session that runs past
// midnight, a time before its start is on the next day.
func (s *Service) AddBreak(sessionID string, b Break) error {
	session, err := s.db.GetSessionByID(sessionID)
	if err != nil {
		return fmt.Errorf("that entry no longer exists")
	}
	start, err := timeOn(session.StartTime, b.Start)
	if err != nil {
		return err
	}
	end, err := timeOn(session.StartTime, b.End)
	if err != nil {
		return err
	}
	if session.EndTime != nil && dayKey(*session.EndTime) != dayKey(session.StartTime) {
		if start.Before(session.StartTime.Truncate(time.Minute)) {
			start = start.AddDate(0, 0, 1)
		}
		if end.Before(start) {
			end = end.AddDate(0, 0, 1)
		}
	}
	return s.tracker.AddBreak(session, b.Kind, start, end, s.now())
}

// checkBreaks refuses session times that leave a break outside.
func checkBreaks(breaks []storage.Break, start, end time.Time) error {
	for _, b := range breaks {
		if b.Start.Before(start.Truncate(time.Minute)) || (b.End != nil && b.End.After(end.Add(time.Minute))) {
			return fmt.Errorf("the break at %s would be outside these times", b.Start.Format("15:04"))
		}
	}
	return nil
}

// AddLeave records leave from date on.
func (s *Service) AddLeave(date string, leave NewLeave) error {
	from, err := s.parseDate(date)
	if err != nil {
		return err
	}
	until, err := s.parseDate(leave.Until)
	if err != nil {
		return err
	}
	leaveType, err := work.ParseLeaveType(leave.Type)
	if err != nil {
		return err
	}
	if leave.Start != "" || leave.End != "" {
		if !until.Equal(from) {
			return fmt.Errorf("only leave on one day can have times")
		}
		_, err = s.tracker.AddTimedLeave(leaveType, from, leave.Start, leave.End, leave.Hours, leave.Note)
		return err
	}
	_, err = s.tracker.AddLeave(leaveType, from, until, leave.Hours, leave.Note)
	return err
}

// Save changes the session with the given ID, or adds a missed one to date when
// the ID is empty. Only a running session may be left without an end time.
func (s *Service) Save(date string, edit Session) error {
	day, err := s.parseDate(date)
	if err != nil {
		return err
	}
	session := &storage.WorkSession{}
	if edit.ID != "" {
		if session, err = s.db.GetSessionByID(edit.ID); err != nil {
			return fmt.Errorf("that entry no longer exists")
		}
	}
	running := edit.ID != "" && session.EndTime == nil
	before := *session
	if edit.Project != nil {
		if session.Project, err = s.tracker.ProjectName(*edit.Project); err != nil {
			return err
		}
	}

	start, err := timeOn(day, edit.Start)
	if err != nil {
		return err
	}
	// Keep the seconds of a time that wasn't changed.
	if edit.ID != "" && session.StartTime.Truncate(time.Minute).Equal(start) {
		start = session.StartTime
	}

	breaks, err := s.db.GetBreaks(session.ID)
	if err != nil {
		return err
	}
	_, breakMinutes := storage.BreakMinutes(breaks)

	now := s.now()
	if running && edit.End == "" {
		if start.After(now) {
			return fmt.Errorf("the start time is still to come")
		}
		if err := s.checkOverlap(session.ID, start, now); err != nil {
			return err
		}
		if err := checkBreaks(breaks, start, now); err != nil {
			return err
		}
		session.StartTime, session.Date, session.Note = start, start, edit.Note
		return s.db.UpdateSession(session)
	}

	end, err := timeOn(day, edit.End)
	if err != nil {
		return err
	}
	if edit.NextDay {
		end = end.AddDate(0, 0, 1)
	}
	if session.EndTime != nil && session.EndTime.Truncate(time.Minute).Equal(end) {
		end = *session.EndTime
	}
	switch {
	case !end.After(start):
		return fmt.Errorf("the end time must be after the start time")
	case end.Sub(start) > 24*time.Hour:
		return fmt.Errorf("one entry can't be longer than 24 hours")
	case end.After(now):
		return fmt.Errorf("the end time is still to come")
	case edit.LunchMinutes < 0:
		return fmt.Errorf("lunch can't be less than 0 minutes")
	case time.Duration(edit.LunchMinutes+breakMinutes)*time.Minute > end.Sub(start):
		return fmt.Errorf("lunch and breaks can't be longer than the time at work")
	}
	if err := checkBreaks(breaks, start, end); err != nil {
		return err
	}
	if err := s.checkOverlap(session.ID, start, end); err != nil {
		return err
	}

	session.StartTime, session.Date, session.EndTime = start, start, &end
	session.BreakMinutes, session.Note = edit.LunchMinutes+breakMinutes, edit.Note
	if edit.ID == "" {
		if err := s.db.InsertSession(session); err != nil {
			return err
		}
		return s.db.MarkSessionChanged(session.ID, storage.SessionAdded)
	}
	if err := s.db.UpdateSession(session); err != nil {
		return err
	}
	// Giving an entry its project doesn't change what was recorded.
	if start.Equal(before.StartTime) && before.EndTime != nil && end.Equal(*before.EndTime) &&
		session.BreakMinutes == before.BreakMinutes && session.Note == before.Note {
		return nil
	}
	return s.db.MarkSessionChanged(session.ID, storage.SessionEdited)
}

// Report totals the week, month or year that date is in.
func (s *Service) Report(unit, date string) (*Report, error) {
	day, err := s.parseDate(date)
	if err != nil {
		return nil, err
	}

	var from, next time.Time
	var label, file string
	switch unit {
	case "week":
		from = report.WeekStart(day)
		next = from.AddDate(0, 0, 7)
		year, week := work.WeekNumber(from)
		label = report.Span(from, next.AddDate(0, 0, -1))
		file = fmt.Sprintf("%d-week-%02d", year, week)
	case "month":
		from = time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, day.Location())
		next = from.AddDate(0, 1, 0)
		label = from.Format("January 2006")
		file = from.Format("2006-01")
	case "year":
		from = time.Date(day.Year(), 1, 1, 0, 0, 0, 0, day.Location())
		next = from.AddDate(1, 0, 0)
		label = from.Format("2006")
		file = label
	default:
		return nil, fmt.Errorf("unknown period %q", unit)
	}

	r, err := report.Build(s.db, from, next.AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}
	if r.Overtime, err = s.overtime(r.From, r.To); err != nil {
		return nil, err
	}
	r.Holidays = s.holidaysIn(r.From, r.To)
	groups := map[string]func() []report.Total{"week": r.ByDay, "month": r.ByWeek, "year": r.ByMonth}[unit]
	result := &Report{
		Label:    label,
		Previous: dayKey(from.AddDate(0, 0, -1)),
		Next:     dayKey(next),
		Total:    row(r.Total()),
		Leave:    rows(r.LeaveByType()),
		Rows:     rows(groups()),
		Projects: rows(r.ByProject()),
		Running:  r.Open != nil,
		Holidays: []Holiday{},
		FileName: "kairos-" + file + ".md",
		Markdown: r.Markdown(),
	}
	if unit == "week" {
		if result.WeekPlan, err = s.weekPlan(from); err != nil {
			return nil, err
		}
	}
	for _, h := range r.Holidays {
		result.Holidays = append(result.Holidays, *holidayOf(&h))
	}
	if o := r.Overtime; o != nil {
		result.Overtime = &Overtime{
			ChangeSeconds: int64(o.Change.Seconds()), BalanceSeconds: int64(o.Balance.Seconds()), Until: dayKey(o.Until),
		}
	}
	return result, nil
}

func row(t report.Total) Row {
	return Row{
		Label: t.Label, Days: t.Days, WorkedSeconds: int64(t.Worked.Seconds()),
		LunchSeconds: int64(t.Lunch.Seconds()), BreakSeconds: int64(t.Breaks.Seconds()), LeaveSeconds: int64(t.Leave.Seconds()),
	}
}

func rows(totals []report.Total) []Row {
	result := []Row{}
	for _, t := range totals {
		result = append(result, row(t))
	}
	return result
}
