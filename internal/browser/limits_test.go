package browser

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/kairos/internal/limits"
	"github.com/kairos/internal/tracker"
)

func (f *fixture) limitsOf(country string) {
	f.t.Helper()
	f.ask(Request{Action: "saveLimits", Limits: &tracker.LimitChoice{Country: country, Early: 30}})
}

func (f *fixture) hints(unit, date string) string {
	f.t.Helper()
	text := ""
	for _, h := range f.ask(Request{Action: "dashboard", Unit: unit, Date: date}).Dashboard.LimitHints {
		text += fmt.Sprintf("%s %s %d/%d; ", h.Date[5:], h.Kind, h.Minutes, h.Limit)
	}
	return text
}

func (f *fixture) expect(want, unit, date string) {
	f.t.Helper()
	if got := f.hints(unit, date); got != want {
		f.t.Errorf("hints of the %s = %q\nwant %q", unit, got, want)
	}
}

func TestLimitsFollowTheHolidayCountry(t *testing.T) {
	f := newFixture(t).at(0, "08:00")
	if s := f.do(Request{Action: "status"}); s.Limits != nil {
		t.Fatalf("limits without a country: %+v", s.Limits)
	}
	for country, day := range map[string]int{"AT": 720, "DE": 600} {
		s := f.do(Request{Action: "saveCountry", Country: &tracker.Country{Code: country}})
		if s.Limits == nil || s.Limits.Day != day || s.Limits.Early != 30 {
			t.Errorf("%s: %+v", country, s.Limits)
		}
	}
	// Federal rules cover few jobs in Canada, so they have to be chosen.
	if s := f.do(Request{Action: "saveCountry", Country: &tracker.Country{Code: "CA"}}); s.Limits != nil {
		t.Errorf("Canada = %+v", s.Limits)
	}
	f.limitsOf("CA")
	if s := f.do(Request{Action: "status"}); s.Limits == nil || s.Limits.Week != 48*60 || s.Limits.Place != "Canada" {
		t.Errorf("chosen Canada = %+v", s.Limits)
	}
	f.ask(Request{Action: "saveLimits", Limits: &tracker.LimitChoice{Own: &limits.Limits{Day: 540}}})
	if s := f.do(Request{Action: "status"}); s.Limits.Day != 540 || s.Limits.Week != 0 || s.Limits.Place != "" {
		t.Errorf("own = %+v", s.Limits)
	}
	f.ask(Request{Action: "saveLimits", Limits: &tracker.LimitChoice{Off: true, Country: "AT"}})
	if s := f.do(Request{Action: "status"}); s.Limits != nil {
		t.Errorf("off = %+v", s.Limits)
	}
	f.fails(Request{Action: "saveLimits", Limits: &tracker.LimitChoice{Country: "XX"}}, "no limits")
	f.fails(Request{Action: "saveLimits", Limits: &tracker.LimitChoice{Own: &limits.Limits{Day: 5000}}}, "24 hours")
}

func TestLimitHintsForDays(t *testing.T) {
	f := newFixture(t).at(4, "12:00")
	f.limitsOf("AT")
	f.add(-2, "07:00", "19:30", 30) // exactly 12 hours
	f.add(-1, "08:00", "20:31", 30) // 12:01, 12:30 after stopping
	f.add(0, "07:00", "13:00", 0)   // 10:29 after stopping, no break needed for 6 hours
	f.add(1, "08:00", "14:01", 0)   // 6:01 without a break
	f.add(2, "08:00", "12:00", 0)   // a pause between two entries is a break
	f.add(2, "12:30", "17:00", 0)
	f.expect("01-13 day 721/720; 01-14 rest 629/660; 01-15 break 0/30; ", "week", "2026-01-14")
	f.expect("", "month", "2026-02-01")
}

func TestShortPausesAreNoBreak(t *testing.T) {
	f := newFixture(t).at(1, "12:00")
	f.limitsOf("DE")
	f.add(0, "08:00", "15:00", 0)
	id := f.ask(Request{Action: "day", Date: "2026-01-14"}).Day.Sessions[0].ID
	for _, b := range []Break{{Start: "09:00", End: "09:10"}, {Start: "10:00", End: "10:10"}, {Start: "11:00", End: "11:15"}} {
		f.do(Request{Action: "addBreak", ID: id, Break: b})
	}
	f.expect("01-14 break 15/30; ", "week", "2026-01-14")
}

func TestNightShiftIsOneDay(t *testing.T) {
	f := newFixture(t).at(3, "12:00")
	f.limitsOf("NL")
	f.add(0, "20:00", "01:00", 0) // goes on after midnight
	f.add(1, "01:30", "09:30", 0) // 13 hours together
	f.add(1, "19:00", "23:00", 0) // 9:30 later, on the same date as the end
	f.expect("01-14 day 780/720; 01-14 break 30/45; 01-15 rest 570/660; ", "week", "2026-01-14")
}

func TestSplitDayHasNoShortRest(t *testing.T) {
	f := newFixture(t).at(3, "12:00")
	f.limitsOf("AT")
	f.add(0, "06:00", "10:00", 0)
	f.add(0, "17:00", "21:00", 0)
	f.expect("", "week", "2026-01-14")
}

func TestLimitHintsForWeeks(t *testing.T) {
	f := newFixture(t).at(0, "07:00")
	f.limitsOf("NL")
	for week := 1; week <= 4; week++ {
		for day := 0; day < 5; day++ {
			f.add(-2-7*week+day, "07:00", "18:45", 45) // 55 hours
		}
	}
	f.add(-2-7+5, "08:00", "14:00", 45) // Saturday of last week, 60:15
	f.expect("01-05 week 3615/3600; 01-05 average 3378/3300; 01-05 average 3378/2880; ", "week", "2026-01-07")
	f.expect("", "week", "2026-01-14")
	averages := f.ask(Request{Action: "limits"}).Limits.Averages
	if len(averages) != 2 || !averages[0].Known || averages[0].Now != 3378 {
		t.Errorf("averages = %+v", averages)
	}
}

func TestVacationDoesNotLowerTheAverage(t *testing.T) {
	f := newFixture(t).at(0, "07:00")
	f.limitsOf("GB")
	for week := 1; week <= 6; week++ {
		if week == 2 {
			continue
		}
		for day := 0; day < 5; day++ {
			f.add(-2-7*week+day, "08:00", "18:30", 30) // 50 hours
		}
	}
	f.do(Request{Action: "addLeave", Date: "2025-12-29", Leave: NewLeave{Type: "vacation", Until: "2026-01-02"}})
	if a := f.ask(Request{Action: "limits"}).Limits.Averages[0]; !a.Known || a.Now != 3000 {
		t.Errorf("average = %+v", a)
	}
}

func TestLimitStatusWhileWorking(t *testing.T) {
	f := newFixture(t).at(0, "07:00")
	f.limitsOf("AT")
	f.add(-1, "12:00", "22:30", 30)
	s := f.at(0, "07:30").do(Request{Action: "status"})
	if s.Limits.RestedAt.Format("15:04") != "09:30" || s.Limits.NextStart == nil || dayKey(*s.Limits.NextStart) != "2026-01-14" {
		t.Errorf("before work: %+v", s.Limits)
	}
	f.add(0, "10:00", "12:00", 0)
	f.at(0, "12:45").do(Request{Action: "start"})
	s = f.at(0, "13:00").do(Request{Action: "status"})
	pauses, _ := json.Marshal(s.Limits.Pauses)
	if s.Limits.WorkedSeconds != hours(2) || string(pauses) != "[45]" || dayKey(*s.Limits.NextStart) != "2026-01-15" ||
		s.Limits.RestedAt.Format("02 15:04") != "14 09:30" {
		t.Errorf("while working: %+v", s.Limits)
	}
	// Nothing is planned on Saturday.
	if s = f.at(2, "13:00").do(Request{Action: "status"}); s.Limits.NextStart != nil && dayKey(*s.Limits.NextStart) == "2026-01-17" {
		t.Errorf("Friday: %+v", s.Limits.NextStart)
	}
}
