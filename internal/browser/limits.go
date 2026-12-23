package browser

import (
	"fmt"
	"time"

	"github.com/kairos/internal/limits"
	"github.com/kairos/internal/tracker"
)

// LimitStatus is what the popup needs to follow the limits while work runs.
type LimitStatus struct {
	limits.Limits
	Early int `json:"early"` // minutes before a limit
	// Place is the country the limits are from, or empty for the person's own.
	Place string `json:"place"`
	// WorkedSeconds and Pauses (in minutes) are of ended sessions that the running
	// one goes on with.
	WorkedSeconds int64 `json:"workedSeconds"`
	Pauses        []int `json:"pauses"`
	// RestedAt is when the rest after the last day of work is over.
	RestedAt *time.Time `json:"restedAt"`
	// NextStart is when work usually begins next, if any is planned today or
	// tomorrow.
	NextStart *time.Time `json:"nextStart"`
}

// LimitHint is one day or week in the past that was over a limit.
type LimitHint struct {
	Date    string            `json:"date"` // of a week, its first day
	Kind    tracker.LimitKind `json:"kind"`
	Minutes int               `json:"minutes"`
	Limit   int               `json:"limit"`
	Weeks   int               `json:"weeks,omitempty"`
	Worked  int               `json:"worked,omitempty"`
}

// LimitSettings is everything the page about work time limits shows.
type LimitSettings struct {
	Choice tracker.LimitChoice `json:"choice"`
	Limits limits.Limits       `json:"limits"` // that apply
	// HolidayCountry is where the limits come from if none is chosen.
	HolidayCountry string           `json:"holidayCountry"`
	Countries      []limits.Country `json:"countries"`
	Averages       []LimitAverage   `json:"averages"`
}

type LimitAverage struct {
	limits.Average
	Known bool `json:"known"`
	Now   int  `json:"now"` // minutes a week, up to last week
}

func (s *Service) limitSettings(req Request) (*LimitSettings, error) {
	if req.Action == "saveLimits" {
		if req.Limits == nil {
			return nil, fmt.Errorf("there are no limits to save")
		}
		if err := s.tracker.SetLimitChoice(*req.Limits); err != nil {
			return nil, err
		}
	}
	choice, err := s.tracker.LimitChoice()
	if err != nil {
		return nil, err
	}
	result := &LimitSettings{
		Choice: choice, Limits: s.tracker.LimitsOf(choice), HolidayCountry: s.tracker.Country().Code,
		Countries: limits.All(), Averages: []LimitAverage{},
	}
	averages, err := s.tracker.LimitAverages(result.Limits, s.now())
	if err != nil {
		return nil, err
	}
	for _, a := range averages {
		result.Averages = append(result.Averages, LimitAverage{Average: a.Average, Known: a.Known, Now: a.Now})
	}
	return result, nil
}

// limitStatus is nil if there are no limits to follow.
func (s *Service) limitStatus(now time.Time, usualStart string) (*LimitStatus, error) {
	choice, err := s.tracker.LimitChoice()
	if err != nil || choice.Off {
		return nil, err
	}
	l := s.tracker.LimitsOf(choice)
	if l.Day == 0 && l.Week == 0 && l.Rest == 0 && len(l.Breaks) == 0 && len(l.Averages) == 0 {
		return nil, nil
	}
	status := &LimitStatus{Limits: l, Early: choice.Early, Pauses: []int{}}
	if country := s.tracker.LimitCountry(choice); choice.Own == nil && country != nil {
		status.Place = country.Name
		if len(country.Also) > 0 {
			status.Place = "the EU"
		}
	}

	shifts, err := s.tracker.Shifts(now.AddDate(0, 0, -2), now, l.Rest)
	if err != nil {
		return nil, err
	}
	if last := len(shifts) - 1; last >= 0 && shifts[last].Running {
		status.WorkedSeconds = int64(shifts[last].Worked.Seconds())
		status.Pauses = append(status.Pauses, shifts[last].Pauses...)
		shifts = shifts[:last]
	}
	if last := len(shifts) - 1; last >= 0 && l.Rest > 0 {
		rested := shifts[last].End.Add(time.Duration(l.Rest) * time.Minute)
		status.RestedAt = &rested
	}
	status.NextStart, err = s.nextStart(now, usualStart)
	return status, err
}

// nextStart is the usual start of today if there was no work yet, or else of
// tomorrow. It is nil on days without planned hours or with a whole day of leave.
func (s *Service) nextStart(now time.Time, usualStart string) (*time.Time, error) {
	_, week, err := s.week(now)
	if err != nil {
		return nil, err
	}
	day := now
	for _, d := range week {
		if d.Date == dayKey(now) && d.WorkedSeconds > 0 {
			day = now.AddDate(0, 0, 1)
		}
	}
	open, err := s.db.GetActiveSession()
	if err != nil {
		return nil, err
	}
	if open != nil {
		day = now.AddDate(0, 0, 1)
	}
	if _, week, err = s.week(day); err != nil {
		return nil, err
	}
	for _, d := range week {
		if d.Date == dayKey(day) && d.TargetSeconds > d.LeaveSeconds {
			start, err := timeOn(day, usualStart)
			return &start, err
		}
	}
	return nil, nil
}

func (s *Service) limitHints(from, to time.Time) ([]LimitHint, error) {
	choice, err := s.tracker.LimitChoice()
	if err != nil || choice.Off {
		return []LimitHint{}, err
	}
	found, err := s.tracker.LimitHints(s.tracker.LimitsOf(choice), from, to, s.now())
	if err != nil {
		return nil, err
	}
	hints := []LimitHint{}
	for _, h := range found {
		hints = append(hints, LimitHint{
			Date: dayKey(h.Date), Kind: h.Kind, Minutes: h.Minutes, Limit: h.Limit, Weeks: h.Weeks, Worked: h.Worked,
		})
	}
	return hints, nil
}
