package work

import (
	"testing"
	"time"
)

func TestWeekFromSunday(t *testing.T) {
	t.Cleanup(func() { SetFirstDay(time.Monday) })
	for _, test := range []struct {
		first              time.Weekday
		day, start         string
		wantYear, wantWeek int
	}{
		{time.Monday, "2027-01-03", "2026-12-28", 2026, 53},
		{time.Sunday, "2027-01-02", "2026-12-27", 2027, 1},
		{time.Sunday, "2027-01-03", "2027-01-03", 2027, 2},
		{time.Saturday, "2026-12-25", "2026-12-19", 2026, 52},
		{time.Saturday, "2026-12-26", "2026-12-26", 2027, 1},
	} {
		if err := SetFirstDay(test.first); err != nil {
			t.Fatal(err)
		}
		day, _ := time.Parse("2006-01-02", test.day)
		year, week := WeekNumber(day)
		if start := WeekStart(day).Format("2006-01-02"); start != test.start || year != test.wantYear || week != test.wantWeek {
			t.Errorf("week from %s, %s: starts %s, %d week %d", test.first, test.day, start, year, week)
		}
	}
	if SetFirstDay(7) == nil {
		t.Error("took an eighth day")
	}
}
