package browser

import (
	"github.com/kairos/internal/report"
	"github.com/kairos/internal/storage"
)

// DashboardPage is the address of the full page inside the extension in use.
func (s *Settings) DashboardPage() string {
	id := s.Extension
	if id == "" {
		id = ExtensionID
	}
	return origin(id) + "dashboard.html"
}

// Dashboard is a week, month or year day by day, for the full page.
type Dashboard struct {
	Unit   string         `json:"unit"`
	From   string         `json:"from"`
	To     string         `json:"to"`
	Report *Report        `json:"report"`
	Days   []DashboardDay `json:"days"` // every day from From to To
	// LimitHints are the days and weeks that were over a work time limit.
	LimitHints []LimitHint `json:"limitHints"`
}

// DashboardDay is one day with everything recorded on it.
type DashboardDay struct {
	WeekDay
	Sessions []Session `json:"sessions"`
	Leave    []Leave   `json:"leave"`
}

// Dashboard lists the days of the week, month or year that date is in.
func (s *Service) Dashboard(unit, date string) (*Dashboard, error) {
	totals, err := s.Report(unit, date)
	if err != nil {
		return nil, err
	}
	before, err := s.parseDate(totals.Previous)
	if err != nil {
		return nil, err
	}
	after, err := s.parseDate(totals.Next)
	if err != nil {
		return nil, err
	}
	from, to := before.AddDate(0, 0, 1), after.AddDate(0, 0, -1)

	r, err := report.Build(s.db, from, to)
	if err != nil {
		return nil, err
	}
	sessions := make(map[string][]storage.WorkSession)
	for _, session := range r.Sessions {
		key := dayKey(session.StartTime)
		sessions[key] = append(sessions[key], session)
	}
	leave := make(map[string][]Leave)
	for _, e := range r.Leave {
		key := dayKey(e.Date)
		leave[key] = append(leave[key], leaveOf(e))
	}

	result := &Dashboard{Unit: unit, From: dayKey(from), To: dayKey(to), Report: totals, Days: []DashboardDay{}}
	if result.LimitHints, err = s.limitHints(from, to); err != nil {
		return nil, err
	}
	for monday := report.WeekStart(from); !monday.After(to); monday = monday.AddDate(0, 0, 7) {
		_, week, err := s.week(monday)
		if err != nil {
			return nil, err
		}
		for _, day := range week {
			if day.Date < result.From || day.Date > result.To {
				continue
			}
			own := *r
			own.Sessions, own.Open = sessions[day.Date], nil
			if r.Open != nil && dayKey(r.Open.StartTime) == day.Date {
				own.Open = r.Open
			}
			entry := DashboardDay{WeekDay: day, Sessions: sessionsOf(&own), Leave: leave[day.Date]}
			if entry.Leave == nil {
				entry.Leave = []Leave{}
			}
			result.Days = append(result.Days, entry)
		}
	}
	return result, nil
}
