package browser

import (
	"strings"
	"testing"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

const tuesday = "2026-01-13"

func TestAddMissedSession(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00")
	day := f.ask(Request{Action: "day", Date: tuesday}).Day
	if len(day.Sessions) != 0 || day.LunchMinutes != 30 {
		t.Fatalf("empty day = %+v", day)
	}

	res := f.ask(Request{Action: "save", Date: tuesday,
		Session: Session{Start: "08:00", End: "16:30", LunchMinutes: 30, Note: "forgot"}})
	if res.Day.WorkedSeconds != hours(8) || res.Status.WeekSeconds != hours(8) {
		t.Fatalf("day = %+v, status = %+v", res.Day, res.Status)
	}
	got := res.Day.Sessions[0]
	if got.Change != storage.SessionAdded || got.Note != "forgot" {
		t.Fatalf("session = %+v", got)
	}

	got.End = "17:00"
	res = f.ask(Request{Action: "save", Date: tuesday, Session: got})
	if len(res.Day.Sessions) != 1 || res.Day.WorkedSeconds != hours(8.5) ||
		res.Day.Sessions[0].Change != storage.SessionAdded {
		t.Fatalf("after editing, day = %+v", res.Day)
	}

	res = f.ask(Request{Action: "delete", Date: tuesday, ID: got.ID})
	if len(res.Day.Sessions) != 0 || res.Status.WeekSeconds != 0 {
		t.Fatalf("after deleting, day = %+v", res.Day)
	}
}

func TestSaveRejectsBadTimes(t *testing.T) {
	f := newFixture(t)
	f.add(-1, "08:00", "12:00", 0)
	f.at(0, "09:00")
	for want, session := range map[string]Session{
		"overlaps":            {Start: "11:00", End: "13:00"},
		"must be after":       {Start: "17:00", End: "13:00"},
		"longer than the":     {Start: "13:00", End: "14:00", LunchMinutes: 90},
		"less than 0":         {Start: "13:00", End: "14:00", LunchMinutes: -1},
		"not a time":          {Start: "13:00"},
		"no longer exists":    {ID: "does-not-exist", Start: "13:00", End: "14:00"},
		"longer than 24 hour": {Start: "13:00", End: "14:00", NextDay: true},
	} {
		f.fails(Request{Action: "save", Date: tuesday, Session: session}, want)
	}
	f.fails(Request{Action: "save", Date: "2026-01-14", Session: Session{Start: "08:00", End: "10:00"}}, "still to come")
	// Back to back is not an overlap.
	f.ask(Request{Action: "save", Date: tuesday, Session: Session{Start: "12:00", End: "13:00"}})
}

func TestEditKeepsSecondsAndNight(t *testing.T) {
	f := newFixture(t)
	start := f.at(-1, "22:00").clock.Add(42e9)
	end := f.at(0, "02:00").clock.Add(42e9)
	if err := f.db.InsertSession(&storage.WorkSession{ID: "night-shift", StartTime: start, EndTime: &end}); err != nil {
		t.Fatal(err)
	}
	f.at(0, "09:00")
	session := f.ask(Request{Action: "day", Date: tuesday}).Day.Sessions[0]
	if !session.NextDay {
		t.Fatalf("session = %+v", session)
	}
	session.Note = "night"
	res := f.ask(Request{Action: "save", Date: tuesday, Session: session})
	if res.Day.WorkedSeconds != hours(4) || res.Day.Sessions[0].Change != storage.SessionEdited {
		t.Fatalf("day = %+v", res.Day)
	}
}

func TestMoveStartOfRunningSession(t *testing.T) {
	f := newFixture(t)
	id := f.at(0, "09:00").do(Request{Action: "start"}).Active.ID
	f.at(0, "10:00")
	res := f.ask(Request{Action: "save", Date: "2026-01-14", Session: Session{ID: id, Start: "08:00"}})
	if res.Status.Active == nil || res.Status.Active.Start.Format("15:04") != "08:00" {
		t.Fatalf("active = %+v", res.Status.Active)
	}
	f.fails(Request{Action: "save", Date: "2026-01-14", Session: Session{Start: "09:00", End: "09:30"}}, "overlaps")
}

func TestReports(t *testing.T) {
	f := newFixture(t)
	f.add(-15, "08:00", "12:00", 0) // Tuesday 30 December 2025, in week 1
	f.add(-2, "08:00", "16:30", 30) // Monday, week 3
	f.add(-1, "08:00", "12:00", 0)  // Tuesday, week 3
	friday := wednesday.AddDate(0, 0, 2)
	if _, err := f.tracker.AddLeave(work.LeaveVacation, friday, friday, 0, "a | b"); err != nil {
		t.Fatal(err)
	}
	f.at(0, "09:00")

	for _, tc := range []struct {
		unit, date, label, previous, next, file string
		worked                                  float64
		rows                                    int
	}{
		{"week", "2026-01-14", "12 to 18 Jan 2026", "2026-01-11", "2026-01-19", "kairos-2026-week-03.md", 12, 3},
		{"week", "2025-12-30", "29 Dec 2025 to 4 Jan 2026", "2025-12-28", "2026-01-05", "kairos-2026-week-01.md", 4, 1},
		{"month", "2026-01-31", "January 2026", "2025-12-31", "2026-02-01", "kairos-2026-01.md", 12, 1},
		{"year", "2026-01-14", "2026", "2025-12-31", "2027-01-01", "kairos-2026.md", 12, 1},
	} {
		r := f.ask(Request{Action: "report", Unit: tc.unit, Date: tc.date}).Report
		if r.Label != tc.label || r.Previous != tc.previous || r.Next != tc.next || r.FileName != tc.file ||
			r.Total.WorkedSeconds != hours(tc.worked) || len(r.Rows) != tc.rows {
			t.Errorf("%s of %s = %+v", tc.unit, tc.date, r)
		}
	}

	week := f.ask(Request{Action: "report", Unit: "week", Date: "2026-01-14"}).Report
	if week.Total.LeaveSeconds != hours(7.7) {
		t.Errorf("leave = %d", week.Total.LeaveSeconds)
	}
	for _, want := range []string{"**Total worked: 12:00**", "| Vacation ", `a \| b`, "### Week 3 (12 to 18 Jan 2026)"} {
		if !strings.Contains(week.Markdown, want) {
			t.Errorf("no %q in:\n%s", want, week.Markdown)
		}
	}
}

func TestTimesMayIncludeSeconds(t *testing.T) {
	f := newFixture(t)
	id := f.at(0, "09:00").do(Request{Action: "start", At: "08:20:00"}).Active.ID
	f.at(0, "17:00")
	if done := f.do(Request{Action: "stop", ID: id, At: "16:20:00"}); done.TodaySeconds != hours(8) {
		t.Fatalf("today = %d", done.TodaySeconds)
	}
	res := f.ask(Request{Action: "save", Date: tuesday, Session: Session{Start: "08:00:00", End: "09:00:00"}})
	if res.Day.WorkedSeconds != hours(1) {
		t.Fatalf("day = %+v", res.Day)
	}
}

func TestLeave(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00")
	// Friday to Monday; the weekend is skipped.
	res := f.ask(Request{Action: "addLeave", Date: "2026-01-16", Leave: NewLeave{Type: "vacation", Until: "2026-01-19", Note: "ski"}})
	if len(res.Day.Leave) != 1 || !res.Day.Leave[0].FullDay || res.Day.Week[4].LeaveSeconds != hours(7.7) {
		t.Fatalf("day = %+v", res.Day)
	}
	if res.Status.GoalSeconds != hours(38.5-7.7) || res.Status.TargetSeconds != hours(7.7) {
		t.Fatalf("status = %+v", res.Status)
	}
	f.fails(Request{Action: "addLeave", Date: "2026-01-16", Leave: NewLeave{Type: "sick", Until: "2026-01-16", Hours: 2}}, "more than a full day")
	f.fails(Request{Action: "addLeave", Date: "2026-01-16", Leave: NewLeave{Type: "sick", Until: ""}}, "not a date")

	res = f.ask(Request{Action: "deleteLeave", Date: "2026-01-16", ID: res.Day.Leave[0].ID})
	if len(res.Day.Leave) != 0 || res.Status.GoalSeconds != hours(38.5) {
		t.Fatalf("after deleting, day = %+v", res.Day)
	}
}
