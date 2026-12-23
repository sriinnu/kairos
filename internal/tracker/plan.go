package tracker

import (
	"fmt"
	"time"

	"github.com/kairos/internal/work"
)

// maxPlanAhead is how far in advance a change of hours can be entered.
const maxPlanAhead = 366 * 24 * time.Hour

// Load reads earlier plans and holidays, and brings leave from the week of now on in line with
// what is planned. Call it after SetSchedule.
func (t *Tracker) Load(now time.Time) error {
	if err := t.loadPlans(); err != nil {
		return err
	}
	if err := t.loadFormat(); err != nil {
		return err
	}
	if err := t.loadHolidays(); err != nil {
		return err
	}
	if err := t.loadAccounts(); err != nil {
		return err
	}
	if err := t.startBalance(now); err != nil {
		return err
	}
	return t.updateLeave(getWeekStart(now))
}

func (t *Tracker) loadPlans() (err error) {
	t.pastPlans, err = t.db.GetPastPlans()
	return err
}

// PlanOn is the schedule that applies on a day.
func (t *Tracker) PlanOn(day time.Time) work.Schedule {
	day = dateOnly(day, day.Location())
	for _, past := range t.pastPlans {
		if day.Before(past.Until) {
			return past.Plan
		}
	}
	return t.schedule
}

// PlanFrom is the first day of the newest plan, or zero if there was no other.
func (t *Tracker) PlanFrom() time.Time {
	if len(t.pastPlans) == 0 {
		return time.Time{}
	}
	return t.pastPlans[len(t.pastPlans)-1].Until
}

// ChangePlan makes s the plan from a day on. Days before it keep theirs.
func (t *Tracker) ChangePlan(s work.Schedule, from, now time.Time) error {
	from = dateOnly(from, t.db.Location())
	if from.After(now.Add(maxPlanAhead)) {
		return fmt.Errorf("new hours can start at most a year from now")
	}
	before := t.PlanOn(from.AddDate(0, 0, -1))
	old := &before
	if before == s {
		old = nil
	}
	if err := t.db.ReplacePlansFrom(from, old); err != nil {
		return err
	}
	t.SetSchedule(s)
	if err := t.loadPlans(); err != nil {
		return err
	}
	if week := getWeekStart(now); week.Before(from) {
		from = week
	}
	return t.updateLeave(from)
}
