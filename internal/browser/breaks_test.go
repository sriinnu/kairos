package browser

import (
	"strings"
	"testing"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

var usual = work.NewSchedule(38.5, 8.25)

const usualLunch = -1

func TestBreaksComeOnTopOfLunch(t *testing.T) {
	f := newFixture(t)
	f.do(Request{Action: "saveSettings", Settings: &usual})
	id := f.at(0, "08:10").do(Request{Action: "start"}).Active.ID
	f.fails(Request{Action: "endBreak"}, "not on a break")
	on := f.at(0, "10:00").do(Request{Action: "startBreak", Break: Break{Kind: storage.BreakOther}})
	if on.Active.OnBreakSince == nil || on.TargetSeconds != hours(8.25) {
		t.Fatalf("status = %+v", on)
	}
	f.fails(Request{Action: "startBreak", Break: Break{Kind: storage.BreakLunch}}, "already on a break")
	back := f.at(0, "10:20").do(Request{Action: "endBreak"})
	if back.Active.OnBreakSince != nil || len(back.Active.Breaks) != 1 || back.Active.Breaks[0].Minutes != 20 {
		t.Fatalf("active = %+v", back.Active)
	}
	// 08:10, 8:15 of work, 30 minutes of lunch and a 20-minute break.
	done := f.at(0, "17:15").do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch})
	if done.TodaySeconds != hours(8.25) {
		t.Fatalf("today = %d", done.TodaySeconds)
	}
	if s := done.Sessions[0]; s.LunchMinutes != 30 || s.BreakMinutes != 20 {
		t.Fatalf("session = %+v", s)
	}
}

func TestClockedLunch(t *testing.T) {
	for back, want := range map[string]int{"12:20": 30, "12:45": 45} {
		f := newFixture(t)
		id := f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
		f.at(0, "12:00").do(Request{Action: "startBreak", Break: Break{Kind: storage.BreakLunch}})
		f.at(0, back).do(Request{Action: "endBreak"})
		done := f.at(0, "17:00").do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch})
		if got := done.Sessions[0].LunchMinutes; got != want {
			t.Errorf("lunch until %s = %d, want %d", back, got, want)
		}
	}
}

func TestUsualLunchComesOffAtLunchtime(t *testing.T) {
	for _, tc := range []struct {
		start, end string
		want       int
	}{
		{"08:20", "09:40", 0},
		{"08:00", "12:10", 10},
		{"08:00", "14:00", 30},
		{"13:00", "17:00", 0}, // came after lunch
		{"13:00", "21:30", 30},
		{"05:00", "11:30", 30}, // 6 hours without lunch
	} {
		f := newFixture(t)
		id := f.at(0, tc.start).do(Request{Action: "start"}).Active.ID
		done := f.at(0, tc.end).do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch})
		if got := done.Sessions[0].LunchMinutes; got != tc.want {
			t.Errorf("%s to %s: lunch = %d, want %d", tc.start, tc.end, got, tc.want)
		}
	}
}

func TestLunchAfterAShortPause(t *testing.T) {
	f := newFixture(t)
	f.add(0, "08:00", "12:00", 0)
	active := f.at(0, "12:05").do(Request{Action: "start"}).Active
	if active.LunchMinutes != 30 || active.LunchFrom.Format("15:04") != "12:05" {
		t.Fatalf("active = %+v", active)
	}
	done := f.at(0, "14:00").do(Request{Action: "stop", ID: active.ID, LunchMinutes: usualLunch})
	if got := done.Sessions[1].LunchMinutes; got != 30 {
		t.Fatalf("lunch = %d", got)
	}
}

// The part of a break in lunchtime is lunch, and the rest of lunch is still due.
func TestBreakAtLunchtimeCountsAsLunch(t *testing.T) {
	for _, tc := range []struct {
		from, to, end string
		lunch, breaks int
	}{
		{"12:00", "12:30", "16:00", 30, 0},
		{"11:50", "12:20", "16:00", 30, 10},
		{"11:50", "12:20", "12:25", 25, 10},
		{"12:20", "13:00", "16:00", 30, 30},
		{"10:00", "10:20", "16:00", 30, 20},
	} {
		f := newFixture(t)
		id := f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
		f.at(0, tc.from).do(Request{Action: "startBreak", Break: Break{Kind: storage.BreakOther}})
		f.at(0, tc.to).do(Request{Action: "endBreak"})
		done := f.at(0, tc.end).do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch})
		if s := done.Sessions[0]; s.LunchMinutes != tc.lunch || s.BreakMinutes != tc.breaks {
			t.Errorf("break %s to %s: session = %+v", tc.from, tc.to, s)
		}

		// Adding the same break afterwards gives the same hours.
		f = newFixture(t)
		id = f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
		f.at(0, tc.end).do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch})
		res := f.ask(Request{Action: "addBreak", Date: "2026-01-14", ID: id, Break: Break{Start: tc.from, End: tc.to}})
		if tc.end == "16:00" && res.Day.WorkedSeconds != done.TodaySeconds {
			t.Errorf("break %s to %s added later: worked %d, want %d", tc.from, tc.to, res.Day.WorkedSeconds, done.TodaySeconds)
		}
	}
}

func TestLunchAtOtherTimes(t *testing.T) {
	for _, tc := range []struct{ from, to string }{{"11:00", "11:30"}, {"13:00", "13:30"}, {"14:00", "14:10"}} {
		f := newFixture(t)
		id := f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
		f.at(0, tc.from).do(Request{Action: "startBreak", Break: Break{Kind: storage.BreakLunch}})
		f.at(0, tc.to).do(Request{Action: "endBreak"})
		done := f.at(0, "16:30").do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch})
		if done.TodaySeconds != hours(8) {
			t.Errorf("lunch %s to %s: today = %d", tc.from, tc.to, done.TodaySeconds)
		}
	}
}

func TestNightShift(t *testing.T) {
	night := usual
	night.LunchStart, night.LunchEnd = "23:45", "00:30"
	f := newFixture(t)
	f.at(-1, "20:00").do(Request{Action: "saveSettings", Settings: &night})
	id := f.do(Request{Action: "start"}).Active.ID
	f.at(0, "05:00").do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch})
	if day := f.ask(Request{Action: "day", Date: tuesday}).Day; day.WorkedSeconds != hours(8.25) {
		t.Fatalf("day = %+v", day)
	}
}

func TestOwnHoursForEachDay(t *testing.T) {
	// Part-time: no Wednesday, Saturday morning, lunch on Monday only.
	week := work.Schedule{LunchStart: "13:00", LunchEnd: "14:00"}
	week.Days[0] = work.DayPlan{Hours: 8, Lunch: true}
	week.Days[1] = work.DayPlan{Hours: 6}
	week.Days[5] = work.DayPlan{Hours: 4.5}
	f := newFixture(t)
	res := f.at(0, "08:00").do(Request{Action: "saveSettings", Settings: &week})
	if res.TargetSeconds != 0 || res.GoalSeconds != hours(18.5) || res.Week[5].TargetSeconds != hours(4.5) {
		t.Fatalf("status = %+v", res)
	}
	id := f.do(Request{Action: "start"}).Active.ID
	if done := f.at(0, "15:00").do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch}); done.TodaySeconds != hours(7) {
		t.Fatalf("today = %d", done.TodaySeconds)
	}
	// Leave skips the free days.
	day := f.ask(Request{Action: "addLeave", Date: "2026-01-14", Leave: NewLeave{Type: "vacation", Until: "2026-01-18"}}).Day
	if len(day.Leave) != 0 || day.Week[5].LeaveSeconds != hours(4.5) {
		t.Fatalf("day = %+v", day)
	}
}

func TestPastLeaveKeepsItsHours(t *testing.T) {
	f := newFixture(t)
	f.at(0, "08:00")
	for _, date := range []string{"2026-01-08", "2026-01-15"} { // last and this Thursday
		f.ask(Request{Action: "addLeave", Date: date, Leave: NewLeave{Type: "vacation", Until: date}})
	}
	f.ask(Request{Action: "saveSettings", Settings: &usual})
	for date, want := range map[string]float64{"2026-01-08": 7.7, "2026-01-15": 8.25} {
		if got := f.ask(Request{Action: "day", Date: date}).Day.Leave[0].Seconds; got != hours(want) {
			t.Errorf("leave on %s = %d", date, got)
		}
	}
}

func TestEndingWorkEndsTheBreak(t *testing.T) {
	f := newFixture(t)
	id := f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
	f.at(0, "11:00").do(Request{Action: "startBreak", Break: Break{Kind: storage.BreakOther}})
	done := f.at(0, "11:30").do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch})
	if done.TodaySeconds != hours(3) || done.Sessions[0].Breaks[0].End != "11:30" {
		t.Fatalf("status = %+v", done)
	}
}

func TestForgottenBreaks(t *testing.T) {
	f := newFixture(t)
	f.add(-1, "08:00", "16:30", 30)
	f.at(0, "09:00")
	id := f.ask(Request{Action: "day", Date: tuesday}).Day.Sessions[0].ID
	add := func(start, end string) Request {
		return Request{Action: "addBreak", Date: tuesday, ID: id, Break: Break{Start: start, End: end}}
	}
	day := f.ask(add("10:00", "10:20")).Day
	s := day.Sessions[0]
	if day.WorkedSeconds != hours(8)-20*60 || s.BreakMinutes != 20 || s.LunchMinutes != 30 || s.Change != storage.SessionEdited {
		t.Fatalf("day = %+v", day)
	}
	f.fails(add("10:10", "10:30"), "overlaps")
	f.fails(add("07:00", "07:30"), "must be between")
	f.fails(add("11:00", "11:00"), "end after it starts")

	s.Start = "10:10"
	f.fails(Request{Action: "save", Date: tuesday, Session: s}, "outside these times")
	s.Start, s.LunchMinutes = "08:00", 45
	if day = f.ask(Request{Action: "save", Date: tuesday, Session: s}).Day; day.WorkedSeconds != hours(8.5)-65*60 {
		t.Fatalf("day = %+v", day)
	}

	week := f.ask(Request{Action: "report", Unit: "week", Date: tuesday}).Report.Markdown
	if !strings.Contains(week, "| 45 min | 20 min |     7:25 |") {
		t.Errorf("breaks are missing in:\n%s", week)
	}

	day = f.ask(Request{Action: "deleteBreak", Date: tuesday, ID: s.Breaks[0].ID}).Day
	if day.WorkedSeconds != hours(8.5)-45*60 || len(day.Sessions[0].Breaks) != 0 {
		t.Fatalf("after deleting, day = %+v", day)
	}
}

func TestSettings(t *testing.T) {
	f := newFixture(t)
	friday := "2026-01-16"
	f.at(0, "09:00")
	f.ask(Request{Action: "addLeave", Date: friday, Leave: NewLeave{Type: "vacation", Until: friday}})
	res := f.ask(Request{Action: "saveSettings", Date: friday, Settings: &usual})
	if res.Status.TargetSeconds != hours(8.25) || res.Day.Week[4].TargetSeconds != hours(5.5) || res.Day.Week[5].TargetSeconds != 0 {
		t.Fatalf("status = %+v, day = %+v", res.Status, res.Day)
	}
	// A full day of leave is worth that day's hours.
	if res.Status.GoalSeconds != hours(33) {
		t.Fatalf("goal = %d", res.Status.GoalSeconds)
	}
	bad := usual
	bad.Days[0].Hours = 25
	f.fails(Request{Action: "saveSettings", Settings: &bad}, "Monday must have")
	bad = usual
	bad.LunchEnd = "12:00"
	f.fails(Request{Action: "saveSettings", Settings: &bad}, "end after it starts")
	bad.LunchEnd = "noon"
	f.fails(Request{Action: "saveSettings", Settings: &bad}, "times like 12:00")
	f.fails(Request{Action: "saveSettings", Settings: &work.Schedule{LunchStart: "12:00", LunchEnd: "12:30"}}, "at least one day")
}

// The question about time away adds lunch and breaks while the session runs.
func TestAddedLunchReplacesTheUsualOne(t *testing.T) {
	f := newFixture(t)
	id := f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
	f.at(0, "15:00")
	f.do(Request{Action: "addBreak", ID: id, Break: Break{Kind: storage.BreakLunch, Start: "12:40", End: "13:40"}})
	f.do(Request{Action: "addBreak", ID: id, Break: Break{Kind: storage.BreakOther, Start: "14:10", End: "14:35"}})
	done := f.at(0, "17:00").do(Request{Action: "stop", ID: id, LunchMinutes: usualLunch})
	if s := done.Sessions[0]; s.LunchMinutes != 60 || s.BreakMinutes != 25 {
		t.Fatalf("session = %+v", s)
	}
	f.fails(Request{Action: "addBreak", ID: id, Break: Break{Kind: storage.BreakLunch, Start: "15:00", End: "15:30"}}, "minutes of lunch")
}
