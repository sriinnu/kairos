package tracker

import (
	"time"

	"github.com/kairos/internal/work"
)

// WeekPlan is what has to be worked in a week, and why.
type WeekPlan struct {
	Planned int      // minutes, as if nothing were off
	Off     []DayOff // in order of their first day
	Days    []PlanDay
}

// DayOff is one holiday, or one kind of leave with all its days in the week.
type DayOff struct {
	Holiday work.HolidayKind // empty for leave
	Leave   work.LeaveType   // empty for a holiday
	Label   string
	Minutes int
	Days    []time.Time
}

// PlanDay is a day on which something has to be worked.
type PlanDay struct {
	Date    time.Time
	Minutes int
}

// Goal is what is left of the plan after the days off, in minutes.
func (p *WeekPlan) Goal() int {
	goal := p.Planned
	for _, off := range p.Off {
		goal -= off.Minutes
	}
	return goal
}

// WeekPlan takes holidays and leave off the hours of the week that starts on
// first. Each hour is taken off once, and leave that doesn't count toward the
// goal isn't taken off at all.
func (t *Tracker) WeekPlan(first time.Time) (*WeekPlan, error) {
	leave, err := t.leaveSummary(first, first.AddDate(0, 0, 6))
	if err != nil {
		return nil, err
	}
	plan := &WeekPlan{}
	for i := 0; i < 7; i++ {
		day := first.AddDate(0, 0, i)
		full, left := t.PlanOn(day).DayMinutes(day), t.PlannedMinutes(day)
		plan.Planned += full
		if h := t.HolidayOn(day); h != nil && left < full {
			plan.takeOff(DayOff{Holiday: h.Kind, Label: h.Name}, full-left, day)
		}
		for _, e := range leave.OnDay(day) {
			if minutes := min(e.Minutes, left); minutes > 0 && t.LeaveCounts(e.Type) {
				plan.takeOff(DayOff{Leave: e.Type, Label: e.Type.Label()}, minutes, day)
				left -= minutes
			}
		}
		if left > 0 {
			plan.Days = append(plan.Days, PlanDay{Date: day, Minutes: left})
		}
	}
	return plan, nil
}

func (p *WeekPlan) takeOff(kind DayOff, minutes int, day time.Time) {
	for i := range p.Off {
		off := &p.Off[i]
		if off.Holiday != kind.Holiday || off.Leave != kind.Leave || off.Label != kind.Label {
			continue
		}
		off.Minutes += minutes
		if !off.Days[len(off.Days)-1].Equal(day) {
			off.Days = append(off.Days, day)
		}
		return
	}
	kind.Minutes, kind.Days = minutes, []time.Time{day}
	p.Off = append(p.Off, kind)
}
