package browser

import (
	"fmt"
	"slices"
	"time"

	"github.com/kairos/internal/report"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
)

// Balance is the overtime until yesterday, with the hours carried over.
type Balance struct {
	Seconds        int64  `json:"seconds"`
	Since          string `json:"since"`
	OpeningMinutes int    `json:"openingMinutes"`
	// EmptyDays had planned hours but have nothing recorded, so they count as minus.
	EmptyDays int `json:"emptyDays"`
	// Weeks is only filled in by the balance action.
	Weeks []BalanceWeek `json:"weeks,omitempty"`
}

// BalanceWeek is one week's part of the balance, or of what is over of it.
type BalanceWeek struct {
	Monday  string `json:"monday"`
	Label   string `json:"label"`
	Change  int64  `json:"changeSeconds"`
	Seconds int64  `json:"seconds"` // the balance after it
}

// NewBalance is where the balance starts, from the Settings tab.
type NewBalance struct {
	Since          string `json:"since"`
	OpeningMinutes int    `json:"openingMinutes"`
}

// Overtime is a report's part of the balance.
type Overtime struct {
	ChangeSeconds  int64  `json:"changeSeconds"`
	BalanceSeconds int64  `json:"balanceSeconds"` // on Until
	Until          string `json:"until"`
}

func balanceOf(b *tracker.Balance) *Balance {
	return &Balance{
		Seconds: int64(b.Total.Seconds()), Since: dayKey(b.Since),
		OpeningMinutes: int(b.Opening.Minutes()), EmptyDays: b.Empty,
	}
}

// Balance returns the balance after every week.
func (s *Service) Balance() (*Balance, error) {
	b, err := s.tracker.Balance(s.now())
	if err != nil {
		return nil, err
	}
	result := balanceOf(b)
	for _, day := range b.Days {
		monday := report.WeekStart(day.Date)
		if n := len(result.Weeks); n == 0 || result.Weeks[n-1].Monday != dayKey(monday) {
			result.Weeks = append(result.Weeks, BalanceWeek{
				Monday: dayKey(monday), Label: report.Span(monday, monday.AddDate(0, 0, 6)),
			})
		}
		week := &result.Weeks[len(result.Weeks)-1]
		week.Change += int64(day.Change.Seconds())
		week.Seconds = int64(day.Total.Seconds())
	}
	return result, nil
}

// SaveBalance changes where the balance starts.
func (s *Service) SaveBalance(balance *NewBalance) error {
	if balance == nil {
		return fmt.Errorf("there is no balance to save")
	}
	since, err := s.parseDate(balance.Since)
	if err != nil {
		return err
	}
	return s.tracker.SetBalance(since, time.Duration(balance.OpeningMinutes)*time.Minute, s.now())
}

// overtime returns nothing for a period without a day that is over and counts.
func (s *Service) overtime(from, to time.Time) (*report.Overtime, error) {
	b, err := s.tracker.Balance(s.now())
	if err != nil {
		return nil, err
	}
	var result *report.Overtime
	for _, day := range b.Days {
		if day.Date.Before(from) || day.Date.After(to) {
			continue
		}
		if result == nil {
			result = &report.Overtime{}
		}
		result.Change += day.Change
		result.Balance, result.Until = day.Total, day.Date
	}
	return result, nil
}

// SaveSettings changes the hours per day and the lunch from a day on, or from
// this week when from is empty. Earlier days keep the hours they had.
func (s *Service) SaveSettings(settings *work.Schedule, from string) error {
	if settings == nil {
		return fmt.Errorf("there are no settings to save")
	}
	if err := settings.Validate(); err != nil {
		return err
	}
	now := s.now()
	start := report.WeekStart(now)
	if from != "" {
		var err error
		if start, err = s.parseDate(from); err != nil {
			return err
		}
	}
	if err := s.tracker.ChangePlan(*settings, start, now); err != nil {
		return err
	}
	return s.saveSchedule(*settings)
}

// usualStartDays is how far back usualStart looks, and usualStartMin how many
// days it needs to tell.
const (
	usualStartDays = 28
	usualStartMin  = 3
	defaultStart   = "09:00"
)

// usualStart is the middle of the times at which work began on recent work days,
// for the reminder to start.
func (s *Service) usualStart(now time.Time) (string, error) {
	r, err := report.Build(s.db, now.AddDate(0, 0, -usualStartDays), now.AddDate(0, 0, -1))
	if err != nil {
		return "", err
	}
	first := make(map[string]string)
	for _, session := range r.Sessions { // in order, so the first one a day stays
		day := dayKey(session.StartTime)
		if _, seen := first[day]; !seen && s.tracker.PlannedMinutes(session.StartTime) > 0 {
			first[day] = session.StartTime.Format("15:04")
		}
	}
	if len(first) < usualStartMin {
		return defaultStart, nil
	}
	var times []string
	for _, start := range first {
		times = append(times, start)
	}
	slices.Sort(times)
	return times[len(times)/2], nil
}
