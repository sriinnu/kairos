package browser

import (
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/work"
)

// The fixture plans 7.7 hours from Monday to Friday.
const planned = 7.7

func (f *fixture) load() {
	f.t.Helper()
	if err := f.tracker.Load(f.now()); err != nil {
		f.t.Fatal(err)
	}
}

func TestBalanceStartsWithTheFirstEntry(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	if b := f.do(Request{Action: "status"}).Balance; b.Seconds != 0 || b.Since != "2026-01-12" || b.EmptyDays != 0 {
		t.Fatalf("before any entry: %+v", b)
	}
	f.add(-1, "08:00", "17:00", 30) // Tuesday, 8.5 hours
	f.add(0, "06:00", "08:00", 0)   // today isn't over
	if b := f.do(Request{Action: "status"}).Balance; b.Seconds != hours(8.5-planned) || b.EmptyDays != 0 {
		t.Fatalf("after Tuesday: %+v", b)
	}
	// On Friday, Wednesday counts and Thursday has nothing recorded.
	b := f.at(2, "09:00").do(Request{Action: "status"}).Balance
	if b.Seconds != hours(8.5+2-3*planned) || b.EmptyDays != 1 {
		t.Fatalf("on Friday: %+v", b)
	}
}

func TestBalanceWithLeaveAndOpening(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	f.ask(Request{Action: "addLeave", Date: "2026-01-09", Leave: NewLeave{Type: "vacation", Until: "2026-01-12"}})
	f.add(-1, "08:00", "15:42", 0)
	f.add(-4, "08:00", "09:00", 0) // Saturday, all of it overtime
	b := f.do(Request{Action: "saveBalance", Balance: &NewBalance{Since: "2026-01-09", OpeningMinutes: -90}}).Balance
	if b.Seconds != hours(-0.5) || b.OpeningMinutes != -90 {
		t.Fatalf("balance = %+v", b)
	}
	weeks := f.ask(Request{Action: "balance"}).Balance.Weeks
	if len(weeks) != 2 || weeks[0].Change != hours(1) || weeks[0].Seconds != hours(-0.5) || weeks[1].Change != 0 || weeks[1].Monday != "2026-01-12" {
		t.Fatalf("weeks = %+v", weeks)
	}
	report := f.ask(Request{Action: "report", Unit: "month", Date: "2026-01-14"}).Report
	if o := report.Overtime; o == nil || o.ChangeSeconds != hours(1) || o.BalanceSeconds != hours(-0.5) || o.Until != "2026-01-13" {
		t.Fatalf("overtime = %+v", o)
	}
	for _, want := range []string{"Compared with the plan until 13 Jan", "+1:00", "Overtime balance on 13 Jan 2026", "-0:30"} {
		if !strings.Contains(report.Markdown, want) {
			t.Errorf("%q is missing in:\n%s", want, report.Markdown)
		}
	}
	if o := f.ask(Request{Action: "report", Unit: "week", Date: "2025-12-01"}).Report.Overtime; o != nil {
		t.Fatalf("a week before the start has overtime %+v", o)
	}
	f.fails(Request{Action: "saveBalance", Balance: &NewBalance{Since: "2026-02-01"}}, "in the future")
}

func TestForgottenSessionWaitsForItsEnd(t *testing.T) {
	f := newFixture(t)
	f.at(-1, "08:00").load()
	id := f.do(Request{Action: "start"}).Active.ID
	if b := f.at(0, "08:00").do(Request{Action: "status"}).Balance; b.Seconds != 0 {
		t.Fatalf("balance = %+v", b)
	}
	if b := f.do(Request{Action: "stop", ID: id, At: "16:12", LunchMinutes: 30}).Balance; b.Seconds != 0 {
		t.Fatalf("after ending it: %+v", b)
	}
}

func TestNewHoursKeepEarlierDays(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	f.add(-6, "08:00", "15:42", 0) // Thursday of last week, as planned
	f.ask(Request{Action: "saveBalance", Balance: &NewBalance{Since: "2026-01-08"}})

	halfTime := work.EvenSchedule(20)
	res := f.ask(Request{Action: "saveSettings", Date: "2026-01-08", Settings: &halfTime})
	if got := res.Day.Week[3].TargetSeconds; got != hours(planned) {
		t.Fatalf("last Thursday has %d planned", got)
	}
	if res.Status.TargetSeconds != hours(4) || res.Status.GoalSeconds != hours(20) || res.Status.SettingsFrom != "2026-01-12" {
		t.Fatalf("status = %+v", res.Status)
	}
	// Friday of last week, then Monday and Tuesday with the new hours.
	if got := res.Status.Balance.Seconds; got != hours(-planned-8) {
		t.Fatalf("balance = %d", got)
	}

	// The same hours from an earlier day on correct the past.
	res = f.ask(Request{Action: "saveSettings", Date: "2026-01-08", Settings: &halfTime, From: "2026-01-05"})
	if got := res.Day.Week[3].TargetSeconds; got != hours(4) {
		t.Fatalf("last Thursday has %d planned after correcting it", got)
	}

	// Hours that start later change nothing until then.
	full := work.EvenSchedule(40)
	res = f.ask(Request{Action: "saveSettings", Date: "2026-02-02", Settings: &full, From: "2026-02-01"})
	if res.Status.TargetSeconds != hours(4) || res.Day.Week[0].TargetSeconds != hours(8) || res.Status.SettingsFrom != "2026-02-01" {
		t.Fatalf("status = %+v", res.Status)
	}
	f.fails(Request{Action: "saveSettings", Settings: &full, From: "2028-01-01"}, "at most a year")
}

func TestChangeInTheMiddleOfAWeek(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	halfTime := work.EvenSchedule(20)
	status := f.do(Request{Action: "saveSettings", Settings: &halfTime, From: "2026-01-15"})
	if status.GoalSeconds != hours(3*planned+2*4) || status.TargetSeconds != hours(planned) {
		t.Fatalf("status = %+v", status)
	}
}

func TestCarryBalance(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	f.ask(Request{Action: "saveBalance", Balance: &NewBalance{Since: "2026-01-08", OpeningMinutes: 60}})
	f.add(-6, "08:00", "17:42", 0)
	f.add(-5, "08:00", "15:42", 0)
	before := f.do(Request{Action: "status"}).Balance.Seconds
	if err := f.tracker.CarryBalance(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	b := f.do(Request{Action: "status"}).Balance
	if b.Seconds != before || b.OpeningMinutes != 180 || b.Since != "2026-01-10" {
		t.Fatalf("balance = %+v, want %d seconds", b, before)
	}
}

func TestUsualStart(t *testing.T) {
	f := newFixture(t)
	f.at(0, "07:00")
	if got := f.do(Request{Action: "status"}).UsualStart; got != "09:00" {
		t.Fatalf("without entries: %s", got)
	}
	f.add(-1, "08:10", "12:00", 0)
	f.add(-1, "13:00", "17:00", 0)
	f.add(-2, "08:20", "16:00", 0)
	f.add(-3, "11:00", "12:00", 0) // Sunday
	f.add(-5, "07:50", "16:00", 0)
	if got := f.do(Request{Action: "status"}).UsualStart; got != "08:10" {
		t.Fatalf("usual start = %s", got)
	}
}
