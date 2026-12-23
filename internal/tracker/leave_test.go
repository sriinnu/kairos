package tracker

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// newLeaveTracker uses a temporary database and a fixed time: Wed 2027-02-03.
func newLeaveTracker(t *testing.T) (*Tracker, *storage.Database, *time.Location) {
	t.Helper()
	loc := time.FixedZone("UTC+13", 13*3600) // local dates differ from UTC dates
	db, err := storage.New(filepath.Join(t.TempDir(), "test.db"), loc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tr := NewWithLocation(db, 38.5, loc)
	tr.nowFn = func() time.Time { return time.Date(2027, 2, 3, 10, 0, 0, 0, loc) }
	return tr, db, loc
}

func wantHours(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.001 {
		t.Errorf("%s = %.3f, want %.3f", name, got, want)
	}
}

func TestLeaveCountsTowardGoalButNotWorkedHours(t *testing.T) {
	tr, db, loc := newLeaveTracker(t)
	start := time.Date(2027, 2, 1, 8, 0, 0, 0, loc)
	end := start.Add(8 * time.Hour)
	if err := db.InsertSession(&storage.WorkSession{StartTime: start, EndTime: &end, BreakMinutes: 30}); err != nil {
		t.Fatal(err)
	}
	day := func(d int) time.Time { return time.Date(2027, 2, d, 0, 0, 0, 0, loc) }
	for _, l := range []struct {
		kind  work.LeaveType
		day   int
		hours float64
	}{{work.LeaveSick, 3, 2.5}, {work.LeaveVacation, 4, 0}, {work.LeaveTimeOff, 5, 0}} {
		if _, err := tr.AddLeave(l.kind, day(l.day), day(l.day), l.hours, ""); err != nil {
			t.Fatal(err)
		}
	}

	week, err := tr.GetWeeklyProgress()
	if err != nil {
		t.Fatal(err)
	}
	wantHours(t, "worked", week.TotalHours, 7.5)
	wantHours(t, "leave", week.LeaveHours, 17.9)
	wantHours(t, "remaining", week.RemainingHours, 38.5-7.5-17.9)
	if got := week.RemainingWorkDays(tr.Now()); got != 1 {
		t.Errorf("remaining work days = %d, want 1 (Thu and Fri are leave)", got)
	}
	today, err := tr.GetTodayProgress()
	if err != nil {
		t.Fatal(err)
	}
	wantHours(t, "today leave", today.LeaveHours, 2.5)

	tr.SetLeaveTowardGoal([]work.LeaveType{work.LeaveVacation, work.LeaveSick})
	week, err = tr.GetWeeklyProgress()
	if err != nil {
		t.Fatal(err)
	}
	wantHours(t, "remaining without time off", week.RemainingHours, 38.5-7.5-10.2)
}

func TestAddLeaveRangeSkipsWeekends(t *testing.T) {
	tr, _, loc := newLeaveTracker(t)
	entries, err := tr.AddLeave(work.LeaveVacation, time.Date(2027, 2, 5, 0, 0, 0, 0, loc), time.Date(2027, 2, 9, 0, 0, 0, 0, loc), 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Date.Format("2006-01-02"))
	}
	if s := strings.Join(got, " "); s != "2027-02-05 2027-02-08 2027-02-09" {
		t.Errorf("days = %s", s)
	}
}

func TestAddLeaveRejectsBadInputAndSavesNothing(t *testing.T) {
	tr, db, loc := newLeaveTracker(t)
	day := func(d int) time.Time { return time.Date(2027, 2, d, 0, 0, 0, 0, loc) }
	if _, err := tr.AddLeave(work.LeaveSick, day(3), day(3), 5, ""); err != nil {
		t.Fatal(err)
	}
	for name, l := range map[string]struct {
		from, to time.Time
		hours    float64
	}{
		"overlap in range": {day(1), day(5), 0},
		"over a full day":  {day(1), day(1), 9},
		"negative hours":   {day(1), day(1), -1},
		"not a number":     {day(1), day(1), math.NaN()},
		"weekend only":     {day(6), day(7), 0},
		"end before start": {day(5), day(4), 0},
		"mistyped year":    {day(1), time.Date(2207, 2, 1, 0, 0, 0, 0, loc), 0},
	} {
		if _, err := tr.AddLeave(work.LeaveVacation, l.from, l.to, l.hours, ""); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	entries, err := db.GetLeaveInRange(day(1), day(28))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want only the first", len(entries))
	}
	// Two part-day entries may share a day while they fit.
	if _, err := tr.AddLeave(work.LeaveTimeOff, day(3), day(3), 2.7, ""); err != nil {
		t.Errorf("filling up the day: %v", err)
	}
}

func TestDeleteLeaveByShortID(t *testing.T) {
	tr, db, _ := newLeaveTracker(t)
	entries, err := tr.AddLeave(work.LeaveSick, tr.Now(), tr.Now(), 0, "")
	if err != nil {
		t.Fatal(err)
	}
	found, err := db.GetLeaveByID(entries[0].ID[:8])
	if err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteLeave(found.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetLeaveByID(entries[0].ID); err == nil {
		t.Error("entry still exists after delete")
	}
	if err := db.DeleteLeave(found.ID); err == nil {
		t.Error("deleting a missing entry should fail")
	}
}
