package tracker

import (
	"fmt"
	"slices"
	"time"

	"github.com/kairos/internal/limits"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

const (
	limitsPreference = "limits"

	// defaultEarly is how many minutes before a limit the hint comes.
	defaultEarly = 30
	maxEarly     = 240

	// sameShift is the longest gap within one stretch of work, such as a night
	// shift with a break after midnight.
	sameShift = 3 * time.Hour

	// minAverageWeeks of work are needed before an average says anything.
	minAverageWeeks = 4
)

// LimitChoice is what the person chose for hints about working time.
type LimitChoice struct {
	Off bool `json:"off"`
	// Country is empty to follow the one of the public holidays.
	Country string         `json:"country"`
	Own     *limits.Limits `json:"own,omitempty"` // instead of the country's
	Early   int            `json:"early"`         // minutes
}

// LimitChoice reads the choice, or the one that everybody starts with.
func (t *Tracker) LimitChoice() (LimitChoice, error) {
	c := LimitChoice{Early: defaultEarly}
	_, err := t.db.GetPreference(limitsPreference, &c)
	return c, err
}

func (t *Tracker) SetLimitChoice(c LimitChoice) error {
	if err := c.check(); err != nil {
		return err
	}
	return t.db.SetPreference(limitsPreference, c)
}

func (c LimitChoice) check() error {
	if c.Early < 0 || c.Early > maxEarly {
		return fmt.Errorf("the hint can come at most %d minutes early", maxEarly)
	}
	if c.Country != "" && limits.For(c.Country) == nil {
		return fmt.Errorf("there are no limits for %q", c.Country)
	}
	if c.Own != nil {
		if err := c.Own.Check(); err != nil {
			return err
		}
	}
	return nil
}

// LimitCountry is where the limits of a choice come from, or nil.
func (t *Tracker) LimitCountry(c LimitChoice) *limits.Country {
	if c.Country != "" {
		return limits.For(c.Country)
	}
	return limits.For(t.country.Code)
}

// LimitsOf are the limits of a choice, also while it is off.
func (t *Tracker) LimitsOf(c LimitChoice) limits.Limits {
	if c.Own != nil {
		return *c.Own
	}
	country := t.LimitCountry(c)
	if country == nil || (country.Optional && c.Country == "") {
		return limits.Limits{}
	}
	return country.Limits
}

// Shift is work without a real rest in between. It belongs to the day it began.
type Shift struct {
	Start, End time.Time // End is the start of the last session while that runs
	Worked     time.Duration
	Pauses     []int // minutes, of ended sessions and between them
	Running    bool
}

// breakMinutes are the pauses that are long enough to count toward a break.
func (s Shift) breakMinutes(b limits.Break) (total int) {
	for _, minutes := range s.Pauses {
		if minutes >= b.Part {
			total += minutes
		}
	}
	return total
}

// Shifts joins the sessions that start from one day to another, inclusive.
func (t *Tracker) Shifts(from, to time.Time, rest int) ([]Shift, error) {
	first := dateOnly(from, t.db.Location())
	sessions, err := t.db.GetSessionsInRange(first, to)
	if err != nil {
		return nil, err
	}
	breaks, err := t.db.GetAllBreaks()
	if err != nil {
		return nil, err
	}
	sameDay := time.Duration(rest) * time.Minute
	if rest == 0 {
		sameDay = 8 * time.Hour
	}
	var shifts []Shift
	for _, s := range sessions {
		if s.StartTime.Before(first) {
			continue
		}
		var last *Shift
		if len(shifts) > 0 {
			last = &shifts[len(shifts)-1]
			gap := s.StartTime.Sub(last.End)
			// Work in the morning and again in the evening is one day.
			if gap < sameShift || (gap < sameDay && sameDate(last.Start, s.StartTime)) {
				if minutes := int(gap.Minutes()); minutes > 0 {
					last.Pauses = append(last.Pauses, minutes)
				}
			} else {
				last = nil
			}
		}
		if last == nil {
			shifts = append(shifts, Shift{Start: s.StartTime})
			last = &shifts[len(shifts)-1]
		}
		if s.EndTime == nil {
			last.End, last.Running = s.StartTime, true
			continue
		}
		last.End = *s.EndTime
		last.Worked += worked(s)
		last.Pauses = append(last.Pauses, pausesOf(s, breaks[s.ID])...)
	}
	return shifts, nil
}

func sameDate(a, b time.Time) bool { return a.Format("2006-01-02") == b.Format("2006-01-02") }

func worked(s storage.WorkSession) time.Duration {
	return s.EndTime.Sub(s.StartTime) - time.Duration(s.BreakMinutes)*time.Minute
}

// pausesOf lists the breaks of an ended session. Lunch that wasn't clocked is one
// of them, and lunch right after a break is one pause with it.
func pausesOf(s storage.WorkSession, breaks []storage.Break) []int {
	var pauses []int
	left := s.BreakMinutes
	var end time.Time
	for _, b := range breaks {
		if b.End == nil {
			continue
		}
		minutes := min(b.Minutes(), left)
		left -= minutes
		if len(pauses) > 0 && b.Start.Sub(end) < time.Minute {
			pauses[len(pauses)-1] += minutes
		} else {
			pauses = append(pauses, minutes)
		}
		end = *b.End
	}
	if left > 0 {
		pauses = append(pauses, left)
	}
	return pauses
}

// LimitKind says which limit a hint is about.
type LimitKind string

const (
	LimitDay     LimitKind = "day"
	LimitWeek    LimitKind = "week"
	LimitAverage LimitKind = "average"
	LimitRest    LimitKind = "rest"
	LimitBreak   LimitKind = "break"
)

// LimitHint is a day or week that was over a limit, or had too little rest or
// breaks. A week is dated by its first day.
type LimitHint struct {
	Date    time.Time
	Kind    LimitKind
	Minutes int // worked, rested or paused
	Limit   int // minutes
	Weeks   int // of an average
	Worked  int // minutes, for a break
}

// LimitHints compares ended work from one day to another with the limits. Weeks
// count where they begin, and averages only once a week is over.
func (t *Tracker) LimitHints(l limits.Limits, from, to, now time.Time) ([]LimitHint, error) {
	loc := t.db.Location()
	from, to = dateOnly(from, loc), dateOnly(to, loc)
	// The rest before the first day needs the days before it.
	shifts, err := t.Shifts(from.AddDate(0, 0, -2), to, l.Rest)
	if err != nil {
		return nil, err
	}
	var hints []LimitHint
	for i, s := range shifts {
		day := dateOnly(s.Start, loc)
		if day.Before(from) {
			continue
		}
		if i > 0 {
			rested := int(s.Start.Sub(shifts[i-1].End).Minutes())
			if rested < l.Rest {
				hints = append(hints, LimitHint{Date: day, Kind: LimitRest, Minutes: rested, Limit: l.Rest})
			}
		}
		if s.Running {
			continue // the pages follow it themselves
		}
		minutes := int(s.Worked.Minutes())
		if l.Day > 0 && minutes > l.Day {
			hints = append(hints, LimitHint{Date: day, Kind: LimitDay, Minutes: minutes, Limit: l.Day})
		}
		if b := l.BreakFor(minutes); b != nil && s.breakMinutes(*b) < b.Minutes {
			hints = append(hints, LimitHint{Date: day, Kind: LimitBreak, Minutes: s.breakMinutes(*b), Limit: b.Minutes, Worked: minutes})
		}
	}

	firstWeek := getWeekStart(from)
	if firstWeek.Before(from) {
		firstWeek = firstWeek.AddDate(0, 0, 7)
	}
	lastWeek := getWeekStart(to)
	if thisWeek := getWeekStart(dateOnly(now, loc)); lastWeek.After(thisWeek) {
		lastWeek = thisWeek
	}
	if (l.Week == 0 && len(l.Averages) == 0) || lastWeek.Before(firstWeek) {
		return hints, nil
	}
	weeks, err := t.workedWeeks(firstWeek.AddDate(0, 0, -7*maxAverageWeeks(l)), lastWeek)
	if err != nil {
		return nil, err
	}
	for i, w := range weeks {
		if w.first.Before(firstWeek) {
			continue
		}
		if l.Week > 0 && w.minutes > l.Week {
			hints = append(hints, LimitHint{Date: w.first, Kind: LimitWeek, Minutes: w.minutes, Limit: l.Week})
		}
		if w.first.AddDate(0, 0, 7).After(now) {
			continue
		}
		for _, a := range l.Averages {
			if minutes, known := averageOf(weeks[:i+1], a.Weeks); known && minutes > a.Minutes {
				hints = append(hints, LimitHint{Date: w.first, Kind: LimitAverage, Minutes: minutes, Limit: a.Minutes, Weeks: a.Weeks})
			}
		}
	}
	slices.SortStableFunc(hints, func(a, b LimitHint) int { return a.Date.Compare(b.Date) })
	return hints, nil
}

// LimitAverageNow is where the person is with an average, up to last week. Known is
// false while there are too few weeks.
type LimitAverageNow struct {
	limits.Average
	Known bool
	Now   int // minutes a week
}

func (t *Tracker) LimitAverages(l limits.Limits, now time.Time) ([]LimitAverageNow, error) {
	if len(l.Averages) == 0 {
		return nil, nil
	}
	last := getWeekStart(dateOnly(now, t.db.Location())).AddDate(0, 0, -7)
	weeks, err := t.workedWeeks(last.AddDate(0, 0, -7*maxAverageWeeks(l)), last)
	if err != nil {
		return nil, err
	}
	var result []LimitAverageNow
	for _, a := range l.Averages {
		state := LimitAverageNow{Average: a}
		state.Now, state.Known = averageOf(weeks, a.Weeks)
		result = append(result, state)
	}
	return result, nil
}

func maxAverageWeeks(l limits.Limits) int {
	most := 0
	for _, a := range l.Averages {
		most = max(most, a.Weeks)
	}
	return most
}

// workedWeek is one week for an average. counts is the part of it without
// vacation and sick leave: those must not make long weeks look shorter. It is 0
// before Kairos was used.
type workedWeek struct {
	first   time.Time
	minutes int
	counts  float64
}

func (t *Tracker) workedWeeks(first, last time.Time) ([]workedWeek, error) {
	end := last.AddDate(0, 0, 6)
	sessions, err := t.db.GetSessionsInRange(first, end)
	if err != nil {
		return nil, err
	}
	leave, err := t.db.GetLeaveInRange(first, end)
	if err != nil {
		return nil, err
	}
	workedOn, leaveOn := make(map[string]time.Duration), make(map[string]int)
	for _, s := range sessions {
		if s.EndTime != nil {
			workedOn[s.StartTime.Format("2006-01-02")] += worked(s)
		}
	}
	for _, e := range leave {
		if e.Type != work.LeaveTimeOff {
			leaveOn[e.Date.Format("2006-01-02")] += e.Minutes
		}
	}
	var weeks []workedWeek
	begun := false
	for week := first; !week.After(last); week = week.AddDate(0, 0, 7) {
		var total time.Duration
		planned, off := 0, 0
		for i := 0; i < 7; i++ {
			day := week.AddDate(0, 0, i)
			key := day.Format("2006-01-02")
			full := t.PlanOn(day).DayMinutes(day)
			total += workedOn[key]
			planned += full
			off += min(full, leaveOn[key])
		}
		w := workedWeek{first: week, minutes: int(total.Minutes())}
		begun = begun || total > 0
		if begun && planned > 0 {
			w.counts = 1 - float64(off)/float64(planned)
		}
		weeks = append(weeks, w)
	}
	return weeks, nil
}

// averageOf is the average of the last weeks, up to n of them.
func averageOf(weeks []workedWeek, n int) (minutes int, known bool) {
	total, counts := 0, 0.0
	for _, w := range weeks[max(0, len(weeks)-n):] {
		total += w.minutes
		counts += w.counts
	}
	if counts < float64(min(n, minAverageWeeks)) {
		return 0, false
	}
	return int(float64(total) / counts), true
}
