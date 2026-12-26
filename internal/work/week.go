package work

import (
	"fmt"
	"time"
)

// firstDay is the day a week starts on. It is one setting for the whole program,
// because every total has to use the same weeks.
var firstDay = time.Monday

// SetFirstDay makes weeks start on another day.
func SetFirstDay(day time.Weekday) error {
	if err := CheckFirstDay(day); err != nil {
		return err
	}
	firstDay = day
	return nil
}

func CheckFirstDay(day time.Weekday) error {
	if day < time.Sunday || day > time.Saturday {
		return fmt.Errorf("a week can't start on day %d", day)
	}
	return nil
}

// FirstDay is the day a week starts on.
func FirstDay() time.Weekday { return firstDay }

// WeekStart is the first day of the week that t is in, at the time of t.
func WeekStart(t time.Time) time.Time {
	return t.AddDate(0, 0, -(int(t.Weekday())-int(firstDay)+7)%7)
}

// WeekNumber numbers the week of t. Weeks from Monday are ISO weeks; otherwise
// the week with 1 January is the first, as in the US.
func WeekNumber(t time.Time) (year, week int) {
	if firstDay == time.Monday {
		return t.ISOWeek()
	}
	start := WeekStart(t)
	year = start.AddDate(0, 0, 6).Year()
	first := WeekStart(time.Date(year, 1, 1, 12, 0, 0, 0, time.UTC))
	days := time.Date(start.Year(), start.Month(), start.Day(), 12, 0, 0, 0, time.UTC).Sub(first).Hours() / 24
	return year, int(days)/7 + 1
}
