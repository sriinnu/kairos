package browser

import (
	"testing"

	"github.com/kairos/internal/work"
)

func TestWeekPlanTakesPlannedDaysOff(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	f.ask(country("AT", ""))
	// Epiphany is on Tuesday, 6 January 2026.
	f.ask(Request{Action: "saveHoliday", Holiday: &Holiday{Date: "2026-01-05", Name: "Pongal", Kind: work.HolidayOwn, Off: 0.5}})
	for _, leave := range []struct {
		date string
		NewLeave
	}{
		{"2026-01-06", NewLeave{Type: "vacation", Until: "2026-01-07"}}, // only Wednesday needs it
		{"2026-01-08", NewLeave{Type: "sick", Until: "2026-01-08", Hours: 2}},
		{"2026-01-09", NewLeave{Type: "time_off", Until: "2026-01-09"}},
	} {
		f.ask(Request{Action: "addLeave", Date: leave.date, Leave: leave.NewLeave})
	}
	plan := f.ask(Request{Action: "day", Date: "2026-01-05"}).Day.WeekPlan
	if plan.PlannedSeconds != hours(38.5) || plan.GoalSeconds != hours(planned/2+planned-2) || len(plan.Days) != 2 {
		t.Fatalf("plan = %+v", plan)
	}
	want := []DayOff{
		{Kind: "own", Label: "Pongal", Seconds: hours(planned / 2)},
		{Kind: "public", Label: "Epiphany", Seconds: hours(planned)},
		{Kind: "vacation", Label: "Vacation", Seconds: hours(planned)},
		{Kind: "sick", Label: "Sick leave", Seconds: hours(2)},
		{Kind: "time_off", Label: "Time off", Seconds: hours(planned)},
	}
	for i, off := range plan.Off {
		if off.Kind != want[i].Kind || off.Label != want[i].Label || off.Seconds != want[i].Seconds || len(off.Dates) != 1 {
			t.Errorf("off %d = %+v, want %+v", i, off, want[i])
		}
	}

	// The status has the same goal as the tracker, with leave later in the week.
	f.ask(Request{Action: "addLeave", Date: "2026-01-15", Leave: NewLeave{Type: "time_off", Until: "2026-01-16"}})
	status := f.do(Request{Action: "status"})
	if status.GoalSeconds != hours(3*planned) || status.WeekPlan.GoalSeconds != status.GoalSeconds || len(status.WeekPlan.Off[0].Dates) != 2 {
		t.Fatalf("this week: goal %d, plan %+v", status.GoalSeconds, status.WeekPlan)
	}
}
