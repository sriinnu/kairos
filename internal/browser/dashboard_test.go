package browser

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
)

// maxReplyBytes is the longest answer a browser accepts from a native program.
const maxReplyBytes = 1024 * 1024

func TestDashboardListsEveryDay(t *testing.T) {
	f := newFixture(t)
	f.add(-1, "08:00", "12:00", 0)
	f.add(-1, "13:00", "17:15", 0)
	f.at(0, "09:00").do(Request{Action: "addLeave", Date: "2026-01-15",
		Leave: NewLeave{Type: "vacation", Until: "2026-01-15"}})
	f.do(Request{Action: "start", At: "08:30"})

	for unit, want := range map[string]struct {
		from, to string
		days     int
	}{
		"week":  {"2026-01-12", "2026-01-18", 7},
		"month": {"2026-01-01", "2026-01-31", 31},
		"year":  {"2026-01-01", "2026-12-31", 365},
	} {
		got := f.ask(Request{Action: "dashboard", Unit: unit, Date: "2026-01-14"}).Dashboard
		if got.From != want.from || got.To != want.to || len(got.Days) != want.days {
			t.Fatalf("%s is %s to %s with %d days", unit, got.From, got.To, len(got.Days))
		}
		days := make(map[string]DashboardDay)
		var worked int64
		for _, day := range got.Days {
			days[day.Date] = day
			worked += day.WorkedSeconds
		}
		if worked != got.Report.Total.WorkedSeconds || worked != hours(8.25) {
			t.Errorf("%s: days add up to %d, report says %d", unit, worked, got.Report.Total.WorkedSeconds)
		}
		if day := days[tuesday]; len(day.Sessions) != 2 || day.Sessions[1].End != "17:15" ||
			day.Sessions[0].WorkedSeconds+day.Sessions[1].WorkedSeconds != day.WorkedSeconds {
			t.Errorf("%s: Tuesday = %+v", unit, day)
		}
		if day := days["2026-01-14"]; len(day.Sessions) != 1 || day.Sessions[0].End != "" {
			t.Errorf("%s: the running day = %+v", unit, day)
		}
		if day := days["2026-01-15"]; len(day.Leave) != 1 || !day.Leave[0].FullDay || day.LeaveSeconds != day.TargetSeconds {
			t.Errorf("%s: the vacation day = %+v", unit, day)
		}
	}
	f.fails(Request{Action: "dashboard", Unit: "decade", Date: tuesday}, "unknown period")
}

func TestDashboardYearFitsInOneReply(t *testing.T) {
	f := newFixture(t)
	day := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for ; day.Year() == 2025; day = day.AddDate(0, 0, 1) {
		for _, hour := range []int{8, 13, 18} {
			start := day.Add(time.Duration(hour) * time.Hour)
			end := start.Add(3 * time.Hour)
			session := &storage.WorkSession{StartTime: start, EndTime: &end, Note: "A note of a usual length about the work that was done"}
			if err := f.db.InsertSession(session); err != nil {
				t.Fatal(err)
			}
			pause := start.Add(20 * time.Minute)
			if err := f.db.SaveBreak(&storage.Break{SessionID: session.ID, Kind: storage.BreakOther, Start: start, End: &pause}); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.at(0, "09:00")
	began := time.Now()
	reply, err := json.Marshal(f.ask(Request{Action: "dashboard", Unit: "year", Date: "2025-06-01"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(reply) > maxReplyBytes {
		t.Fatalf("a busy year takes %d bytes, more than the browser accepts", len(reply))
	}
	t.Logf("%d bytes in %s", len(reply), time.Since(began))
}
