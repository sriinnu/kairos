package tracker

import (
	"testing"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// newWorkTracker plans 8.25 hours from Monday to Thursday and 5.5 on Friday, and
// it is Wed 2027-02-03 at 10:00. The balance starts on Monday.
func newWorkTracker(t *testing.T) (*Tracker, *storage.Database, func(day int) time.Time) {
	tr, db, loc := newLeaveTracker(t)
	tr.SetSchedule(work.NewSchedule(38.5, 8.25))
	if err := tr.Load(tr.now()); err != nil {
		t.Fatal(err)
	}
	return tr, db, func(day int) time.Time { return time.Date(2027, 2, day, 0, 0, 0, 0, loc) }
}

func workOn(t *testing.T, db *storage.Database, day time.Time, length time.Duration) string {
	t.Helper()
	start := day.Add(8 * time.Hour)
	end := start.Add(length)
	s := &storage.WorkSession{Date: start, StartTime: start, EndTime: &end}
	if err := db.InsertSession(s); err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func hoursOf(h float64) time.Duration { return time.Duration(h * float64(time.Hour)) }

func addLeave(t *testing.T, tr *Tracker, kind work.LeaveType, day time.Time, hours float64) {
	t.Helper()
	if _, err := tr.AddLeave(kind, day, day, hours, ""); err != nil {
		t.Fatal(err)
	}
}

func TestWorkOnALeaveDay(t *testing.T) {
	type leave struct {
		kind  work.LeaveType
		hours float64 // 0 for the full day
		used  float64
	}
	tests := []struct {
		name    string
		worked  time.Duration
		leave   []leave
		balance time.Duration
	}{
		{"not worked", 0, []leave{{work.LeaveVacation, 0, 8.25}}, 0},
		{"three hours of a vacation day", hoursOf(3), []leave{{work.LeaveVacation, 0, 5.25}}, 0},
		{"seconds don't move the balance", hoursOf(3) + 20*time.Second, []leave{{work.LeaveVacation, 0, 5.25}}, 0},
		{"the whole day", hoursOf(8.25), []leave{{work.LeaveVacation, 0, 0}}, 0},
		{"longer than planned", hoursOf(9), []leave{{work.LeaveVacation, 0, 0}}, hoursOf(0.75)},
		{"half a day of vacation, worked too long", hoursOf(5), []leave{{work.LeaveVacation, 4, 3.25}}, 0},
		{"half a day of vacation, worked too short", hoursOf(4), []leave{{work.LeaveVacation, 4, 4}}, -hoursOf(0.25)},
		{"time off lowers the balance by the rest only", hoursOf(3), []leave{{work.LeaveTimeOff, 0, 5.25}}, -hoursOf(5.25)},
		{"went home sick", hoursOf(3), []leave{{work.LeaveSick, 0, 5.25}}, 0},
		{"a visit to the doctor stays", hoursOf(8), []leave{{work.LeaveSick, 1, 1}}, hoursOf(0.75)},
		{"sick hours come before vacation", hoursOf(3), []leave{{work.LeaveSick, 2, 2}, {work.LeaveVacation, 6.25, 3.25}}, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tr, db, day := newWorkTracker(t)
			tuesday := day(2)
			if err := tr.SetBalance(tuesday, 0, tr.now()); err != nil {
				t.Fatal(err)
			}
			if test.worked > 0 {
				workOn(t, db, tuesday, test.worked)
			}
			for _, l := range test.leave {
				addLeave(t, tr, l.kind, tuesday, l.hours)
			}
			check := func() {
				t.Helper()
				entries, err := db.GetLeaveInRange(tuesday, tuesday)
				if err != nil {
					t.Fatal(err)
				}
				used := make(map[work.LeaveType]float64)
				for _, e := range entries {
					used[e.Type] = e.Hours()
				}
				for _, l := range test.leave {
					wantHours(t, string(l.kind), used[l.kind], l.used)
				}
				b, err := tr.Balance(tr.now())
				if err != nil {
					t.Fatal(err)
				}
				if b.Total != test.balance {
					t.Errorf("balance = %s, want %s", b.Total, test.balance)
				}
			}
			check()
			// Loading again brings full days in line and must not book the rest anew.
			if err := tr.Load(tr.now()); err != nil {
				t.Fatal(err)
			}
			check()
		})
	}
}

func TestDeletedWorkGivesTheLeaveBackAgain(t *testing.T) {
	tr, db, day := newWorkTracker(t)
	id := workOn(t, db, day(2), hoursOf(3))
	addLeave(t, tr, work.LeaveVacation, day(2), 0)
	if err := db.DeleteSession(id); err != nil {
		t.Fatal(err)
	}
	entries, _ := db.GetLeaveInRange(day(2), day(2))
	if len(entries) != 1 || entries[0].Minutes != 495 || !entries[0].FullDay {
		t.Fatalf("leave = %+v", entries)
	}
}

// After "archive month --clean" the sessions are gone, but not what they changed.
func TestCarriedBalanceKeepsUsedLeave(t *testing.T) {
	tr, db, day := newWorkTracker(t)
	if err := tr.SetBalance(day(2), -hoursOf(1.235), tr.now()); err != nil {
		t.Fatal(err)
	}
	id := workOn(t, db, day(2), hoursOf(3))
	addLeave(t, tr, work.LeaveVacation, day(2), 0)
	if err := tr.CarryBalance(day(2), day(3)); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteSession(id); err != nil {
		t.Fatal(err)
	}
	if err := tr.Load(tr.now()); err != nil {
		t.Fatal(err)
	}
	entries, _ := db.GetLeaveInRange(day(2), day(2))
	if len(entries) != 1 || entries[0].Minutes != 315 {
		t.Fatalf("leave = %+v", entries)
	}
	if b, _ := tr.Balance(tr.now()); b.Total != -4446*time.Second {
		t.Fatalf("balance = %s", b.Total)
	}
}

func TestWeekWithWorkOnALeaveDay(t *testing.T) {
	tr, db, day := newWorkTracker(t)
	addLeave(t, tr, work.LeaveVacation, day(3), 0) // today
	workOn(t, db, day(3), hoursOf(1.5))
	week, err := tr.GetWeeklyProgress()
	if err != nil {
		t.Fatal(err)
	}
	wantHours(t, "worked", week.TotalHours, 1.5)
	wantHours(t, "leave", week.LeaveHours, 6.75)
	wantHours(t, "remaining", week.RemainingHours, 38.5-8.25)
	if days := week.RemainingWorkDays(tr.now()); days != 2 {
		t.Errorf("%d work days left, want Thursday and Friday", days)
	}
	plan, err := tr.WeekPlan(day(1))
	if err != nil {
		t.Fatal(err)
	}
	if plan.Goal() != 38*60+30-405 {
		t.Errorf("goal = %d minutes", plan.Goal())
	}
}

func TestLeaveWithTimes(t *testing.T) {
	tr, db, day := newWorkTracker(t)
	timed := func(kind work.LeaveType, day time.Time, from, to string) error {
		_, err := tr.AddTimedLeave(kind, day, from, to, 0, "")
		return err
	}
	used := func(day time.Time) (minutes []int) {
		t.Helper()
		entries, err := db.GetLeaveInRange(day, day)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			minutes = append(minutes, e.Minutes)
		}
		return minutes
	}

	// Work from 8:00 to 14:00 on Monday, then 14:00 to 17:00 off: more than was
	// planned, but both were really that long.
	if err := timed(work.LeaveVacation, day(1), "14:00", "17:00"); err != nil {
		t.Fatal(err)
	}
	workOn(t, db, day(1), 6*time.Hour)
	if got := used(day(1)); len(got) != 1 || got[0] != 180 {
		t.Errorf("leave next to work = %v, want 180", got)
	}
	// Work until 14:00 on Tuesday, with the doctor from 13:30 to 15:00.
	if err := timed(work.LeaveSick, day(2), "13:30", "15:00"); err != nil {
		t.Fatal(err)
	}
	workOn(t, db, day(2), 6*time.Hour)
	if got := used(day(2)); got[0] != 60 {
		t.Errorf("leave during work = %v, want 60", got)
	}
	// Lunch from 12:00 to 12:30 isn't leave.
	if err := timed(work.LeaveSick, day(3), "10:45", "12:15"); err != nil {
		t.Fatal(err)
	}
	if got := used(day(3)); got[0] != 75 {
		t.Errorf("leave into lunch = %v, want 75", got)
	}
	// All of the planned day is just a day of leave.
	if err := timed(work.LeaveVacation, day(4), "08:00", "16:45"); err != nil {
		t.Fatal(err)
	}
	if entries, _ := db.GetLeaveInRange(day(4), day(4)); !entries[0].FullDay || entries[0].Timed() {
		t.Errorf("a whole day = %+v", entries[0])
	}

	for name, err := range map[string]error{
		"overlap":    timed(work.LeaveSick, day(3), "12:00", "13:00"),
		"backwards":  timed(work.LeaveSick, day(5), "10:00", "09:00"),
		"one time":   timed(work.LeaveSick, day(5), "10:00", ""),
		"only lunch": timed(work.LeaveSick, day(8), "12:00", "12:30"),
		"too long":   func() error { _, err := tr.AddTimedLeave(work.LeaveSick, day(5), "10:00", "11:00", 2, ""); return err }(),
	} {
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// A break that was clocked for the doctor isn't work, so the leave stays whole.
func TestLeaveDuringABreak(t *testing.T) {
	tr, db, day := newWorkTracker(t)
	id := workOn(t, db, day(2), 9*time.Hour)
	start, end := day(2).Add(10*time.Hour), day(2).Add(11*time.Hour)
	if err := db.SaveBreak(&storage.Break{SessionID: id, Kind: storage.BreakOther, Start: start, End: &end}); err != nil {
		t.Fatal(err)
	}
	// The second one goes on for half an hour of work after the break.
	for _, test := range []struct {
		to   string
		want int
	}{{"11:00", 60}, {"11:30", 60}} {
		added, err := tr.AddTimedLeave(work.LeaveSick, day(2), "10:00", test.to, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		entries, err := db.GetLeaveInRange(day(2), day(2))
		if err != nil || len(entries) != 1 || entries[0].Minutes != test.want {
			t.Errorf("leave until %s = %+v, %v, want %d minutes", test.to, entries, err, test.want)
		}
		if err := db.DeleteLeave(added[0].ID); err != nil {
			t.Fatal(err)
		}
	}
}

// Cleaning a month must not lower leave in an earlier one, whose sessions are
// still there, and doing it again must change nothing.
func TestCarriedBalanceLeavesEarlierLeaveAlone(t *testing.T) {
	tr, db, day := newWorkTracker(t)
	workOn(t, db, day(1), 3*time.Hour)
	id := workOn(t, db, day(2), 3*time.Hour)
	for _, d := range []int{1, 2} {
		if _, err := tr.AddTimedLeave(work.LeaveVacation, day(d), "10:00", "13:00", 0, ""); err != nil {
			t.Fatal(err)
		}
	}
	// Three hours without lunch, and one of them worked.
	check := func(when string) {
		t.Helper()
		entries, err := db.GetLeaveInRange(day(1), day(2))
		if err != nil || len(entries) != 2 || entries[0].Minutes != 90 || entries[1].Minutes != 90 {
			t.Fatalf("%s: %+v, %v", when, entries, err)
		}
	}
	check("before")
	for range 2 {
		if err := tr.CarryBalance(day(2), day(3)); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSessions([]string{id}); err != nil {
			t.Fatal(err)
		}
		check("after")
	}
}
