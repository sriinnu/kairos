// Package report totals work and leave over a range of days.
package report

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// HTMLMeta keeps standalone reports offline while allowing their inline styles.
const HTMLMeta = `<meta charset="UTF-8">
  <meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">`

// Report covers the days From to To, inclusive. A session belongs to the day it
// started, and only ended sessions are counted.
type Report struct {
	From, To time.Time
	Sessions []storage.WorkSession
	Changes  map[string]storage.SessionChange
	Breaks   map[string][]storage.Break // by session ID
	Leave    []storage.LeaveEntry
	Open     *storage.WorkSession // a session in the range that is still running
	Overtime *Overtime            // set by the caller, who knows what was planned
	Holidays []storage.Holiday    // set by the caller too
}

// Overtime is how far the range is over what was planned, up to Until, and the
// running balance on that day.
type Overtime struct {
	Change  time.Duration
	Balance time.Duration
	Until   time.Time
}

func Build(db *storage.Database, from, to time.Time) (*Report, error) {
	r := &Report{From: StartOfDay(from), To: StartOfDay(to)}
	all, err := db.GetSessionsInRange(r.From, r.To)
	if err != nil {
		return nil, err
	}
	for i, s := range all {
		switch {
		case s.StartTime.Before(r.From): // began earlier and ran into the range
		case s.EndTime == nil:
			r.Open = &all[i]
		default:
			r.Sessions = append(r.Sessions, s)
		}
	}
	if r.Leave, err = db.GetLeaveInRange(r.From, r.To); err != nil {
		return nil, err
	}
	if r.Breaks, err = db.GetAllBreaks(); err != nil {
		return nil, err
	}
	r.Changes, err = db.GetSessionChanges()
	return r, err
}

// TimeOff splits what is taken off an ended session into lunch and other breaks.
func (r *Report) TimeOff(s storage.WorkSession) (lunch, breaks time.Duration) {
	_, other := storage.BreakMinutes(r.Breaks[s.ID])
	other = min(other, s.BreakMinutes)
	return time.Duration(s.BreakMinutes-other) * time.Minute, time.Duration(other) * time.Minute
}

// Worked is the length of an ended session without its break.
func Worked(s storage.WorkSession) time.Duration {
	return s.EndTime.Sub(s.StartTime) - time.Duration(s.BreakMinutes)*time.Minute
}

func leaveLength(e storage.LeaveEntry) time.Duration {
	return time.Duration(e.Minutes) * time.Minute
}

// Total is the hours of one group of days.
type Total struct {
	Label  string
	Worked time.Duration
	Lunch  time.Duration
	Breaks time.Duration // other than lunch
	Leave  time.Duration
	Days   int // days with work
}

// Total adds up the whole range.
func (r *Report) Total() Total {
	totals := r.totals(func(time.Time) string { return "" })
	if len(totals) == 0 {
		return Total{}
	}
	return totals[0]
}

func (r *Report) ByDay() []Total {
	return r.totals(DayLabel)
}

func (r *Report) ByWeek() []Total { return r.totals(r.weekLabel) }

func (r *Report) ByMonth() []Total {
	return r.totals(func(day time.Time) string { return day.Format("January 2006") })
}

// DayLabel is how ByDay names a day.
func DayLabel(day time.Time) string { return day.Format("Mon 2 Jan") }

// NoProject is how ByProject names work without a project.
const NoProject = "No project"

// ByProject returns the work on each project, the most first and work without one
// last. It is empty if the range has no projects.
func (r *Report) ByProject() []Total {
	sessions := make(map[string][]storage.WorkSession)
	for _, s := range r.Sessions {
		sessions[s.Project] = append(sessions[s.Project], s)
	}
	if len(sessions) == 0 || (len(sessions) == 1 && sessions[""] != nil) {
		return nil
	}
	var totals []Total
	for name, own := range sessions {
		part := *r
		part.Sessions, part.Leave = own, nil
		total := part.Total()
		total.Label = name
		totals = append(totals, total)
	}
	sort.Slice(totals, func(i, j int) bool {
		a, b := totals[i], totals[j]
		if (a.Label == "") != (b.Label == "") {
			return b.Label == ""
		}
		if a.Worked != b.Worked {
			return a.Worked > b.Worked
		}
		return a.Label < b.Label
	})
	if last := &totals[len(totals)-1]; last.Label == "" {
		last.Label = NoProject
	}
	return totals
}

// LeaveByType returns the leave of each type that was used.
func (r *Report) LeaveByType() []Total {
	var totals []Total
	types := slices.Clone(work.LeaveTypes)
	for _, e := range r.Leave {
		if !slices.Contains(types, e.Type) {
			types = append(types, e.Type)
		}
	}
	for _, leaveType := range types {
		total := Total{Label: leaveType.Label()}
		for _, e := range r.Leave {
			if e.Type == leaveType {
				total.Leave += leaveLength(e)
			}
		}
		if total.Leave > 0 {
			totals = append(totals, total)
		}
	}
	return totals
}

// weekLabel names the week and the part of it that lies in the report.
func (r *Report) weekLabel(day time.Time) string {
	first := WeekStart(day)
	last := first.AddDate(0, 0, 6)
	if first.Before(r.From) {
		first = r.From
	}
	if last.After(r.To) {
		last = r.To
	}
	_, week := work.WeekNumber(day)
	return fmt.Sprintf("Week %d (%s)", week, Span(first, last))
}

// totals groups by label, in date order, leaving out empty groups.
func (r *Report) totals(label func(time.Time) string) []Total {
	type dayTotal struct {
		worked, lunch, breaks, leave time.Duration
		sessions                     int
	}
	days := make(map[string]*dayTotal)
	on := func(t time.Time) *dayTotal {
		key := t.Format("2006-01-02")
		if days[key] == nil {
			days[key] = &dayTotal{}
		}
		return days[key]
	}
	for _, s := range r.Sessions {
		d := on(s.StartTime)
		d.worked += Worked(s)
		lunch, breaks := r.TimeOff(s)
		d.lunch += lunch
		d.breaks += breaks
		d.sessions++
	}
	for _, e := range r.Leave {
		on(e.Date).leave += leaveLength(e)
	}

	var totals []Total
	for day := r.From; !day.After(r.To); day = day.AddDate(0, 0, 1) {
		d := days[day.Format("2006-01-02")]
		if d == nil {
			continue
		}
		name := label(day)
		if len(totals) == 0 || totals[len(totals)-1].Label != name {
			totals = append(totals, Total{Label: name})
		}
		t := &totals[len(totals)-1]
		t.Worked += d.worked
		t.Lunch += d.lunch
		t.Breaks += d.breaks
		t.Leave += d.leave
		if d.sessions > 0 {
			t.Days++
		}
	}
	return totals
}

func StartOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// WeekStart is the first day of the week that t is in.
func WeekStart(t time.Time) time.Time { return StartOfDay(work.WeekStart(t)) }

// Span writes a range of days without repeating the month or year.
func Span(from, to time.Time) string {
	switch {
	case from.Equal(to):
		return to.Format("2 Jan 2006")
	case from.Year() != to.Year():
		return from.Format("2 Jan 2006") + " to " + to.Format("2 Jan 2006")
	case from.Month() != to.Month():
		return from.Format("2 Jan") + " to " + to.Format("2 Jan 2006")
	}
	return from.Format("2") + " to " + to.Format("2 Jan 2006")
}

// Hours writes a duration as hours and minutes, such as 7:45.
func Hours(d time.Duration) string {
	sign := ""
	if d < 0 {
		sign, d = "-", -d
	}
	minutes := int(d.Minutes())
	return fmt.Sprintf("%s%d:%02d", sign, minutes/60, minutes%60)
}

// Signed writes a difference, such as +1:15.
func Signed(d time.Duration) string {
	d = d.Truncate(time.Minute)
	if d > 0 {
		return "+" + Hours(d)
	}
	return Hours(d)
}
