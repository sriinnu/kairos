package browser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kairos/internal/backup"
	"github.com/kairos/internal/storage"
)

const monday = "2026-01-12"

func (f *fixture) counts() (sessions, leave, holidays int) {
	f.t.Helper()
	for table, count := range map[string]*int{"work_sessions": &sessions, "leave_entries": &leave, "holidays": &holidays} {
		if err := f.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(count); err != nil {
			f.t.Fatal(err)
		}
	}
	return sessions, leave, holidays
}

func TestImportAndUndo(t *testing.T) {
	f := newFixture(t).at(0, "18:00")
	f.add(0, "08:00", "12:00", 0)
	in := Import{
		Work: []ImportWork{
			{Date: monday, Start: "13:00", End: "17:00", Note: "Business trip"},
			{Date: monday, Start: "08:00", End: "12:30", LunchMinutes: 30},
			{Date: tuesday, Start: "22:00", End: "02:00", NextDay: true},
		},
		Leave: []ImportLeave{
			{Date: monday, Type: "sick", Minutes: 75, Note: "Doctor visit"},
			{Date: "2026-01-09", Type: "vacation"},
		},
		Holidays: []ImportHoliday{{Date: "2026-01-06", Name: "Public holiday"}},
	}
	added := f.ask(Request{Action: "import", Import: in}).Imported
	if len(added.Sessions) != 3 || len(added.Leave) != 2 || len(added.Holidays) != 1 {
		t.Fatalf("added %+v", added)
	}
	day := f.ask(Request{Action: "day", Date: monday}).Day
	if day.WorkedSeconds != hours(8) || len(day.Leave) != 1 || day.Leave[0].Seconds != 75*60 || day.Leave[0].FullDay {
		t.Errorf("Monday = %+v", day)
	}
	if day = f.ask(Request{Action: "day", Date: "2026-01-09"}).Day; !day.Leave[0].FullDay {
		t.Errorf("leave without a length = %+v", day.Leave[0])
	}

	f.SetBackups(backup.New(f.db, filepath.Join(t.TempDir(), "data.db")))
	f.do(Request{Action: "undoImport", Undo: *added})
	if sessions, leave, holidays := f.counts(); sessions != 1 || leave != 0 || holidays != 0 {
		t.Errorf("after undo there are %d sessions, %d leave and %d holidays", sessions, leave, holidays)
	}
}

func TestImportSavesAllOrNothing(t *testing.T) {
	f := newFixture(t).at(0, "18:00")
	f.add(0, "08:00", "12:00", 0)
	good := ImportWork{Date: monday, Start: "08:00", End: "12:00"}
	for want, bad := range map[string]ImportWork{
		"overlaps the session": {Date: "2026-01-14", Start: "11:00", End: "13:00"},
		"overlap":              {Date: monday, Start: "11:59", End: "13:00"},
		"still to come":        {Date: "2026-01-14", Start: "17:00", End: "18:01"},
		"must be after":        {Date: tuesday, Start: "09:00", End: "08:00"},
		"lunch":                {Date: tuesday, Start: "08:00", End: "09:00", LunchMinutes: 61},
		"not a time":           {Date: tuesday, Start: "08:00"},
	} {
		f.fails(Request{Action: "import", Import: Import{Work: []ImportWork{good, bad}}}, want)
	}
	f.fails(Request{Action: "import", Import: Import{Work: []ImportWork{good},
		Leave: []ImportLeave{{Date: "2026-01-11", Type: "sick"}}}}, "needs a length")
	if sessions, _, _ := f.counts(); sessions != 1 {
		t.Errorf("a failed import left %d sessions", sessions-1)
	}
}

func TestImportedLeaveTimes(t *testing.T) {
	f := newFixture(t).at(0, "18:00")
	visit := ImportLeave{Date: monday, Type: "sick", Minutes: 75, Start: "10:45", End: "12:15"}
	without := ImportLeave{Date: tuesday, Type: "sick", Minutes: 60, Note: "Doctor visit"}
	added := f.ask(Request{Action: "import", Import: Import{Leave: []ImportLeave{visit, without}}}).Imported
	leave := func(date string) Leave { return f.ask(Request{Action: "day", Date: date}).Day.Leave[0] }
	if got := leave(monday); got.Start != "10:45" || got.End != "12:15" || got.Seconds != 75*60 {
		t.Errorf("imported %+v", got)
	}

	times := []storage.LeaveTimes{{ID: added.Leave[1], Start: "09:00", End: "10:00"}}
	f.fails(Request{Action: "addLeaveTimes", LeaveTimes: times}, "backup")
	f.SetBackups(backup.New(f.db, filepath.Join(t.TempDir(), "data.db")))
	before := leave(tuesday)
	path := f.ask(Request{Action: "addLeaveTimes", LeaveTimes: times}).Before
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
	after := leave(tuesday)
	if after.Start != "09:00" || after.End != "10:00" {
		t.Errorf("times were not added: %+v", after)
	}
	if after.Start, after.End = "", ""; after != before {
		t.Errorf("more than the times changed: %+v, was %+v", after, before)
	}
	// Times that are there stay.
	f.at(0, "18:01")
	f.fails(Request{Action: "addLeaveTimes", LeaveTimes: times}, "changed meanwhile")
	f.fails(Request{Action: "addLeave", Date: monday, Leave: NewLeave{Type: "sick", Until: tuesday, Start: "08:00", End: "09:00"}}, "one day")
}
