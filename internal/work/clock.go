package work

import (
	"fmt"
	"time"
)

// ClockSpan reads two times on the same day, such as 09:00 and 10:30, as minutes
// from midnight.
func ClockSpan(from, to string) (start, end int, err error) {
	for _, clock := range []struct {
		text    string
		minutes *int
	}{{from, &start}, {to, &end}} {
		t, err := time.Parse("15:04", clock.text)
		if err != nil || len(clock.text) != 5 {
			return 0, 0, fmt.Errorf("%q is not a time like 08:45", clock.text)
		}
		*clock.minutes = t.Hour()*60 + t.Minute()
	}
	if end <= start {
		return 0, 0, fmt.Errorf("the end time must be after the start time")
	}
	return start, end, nil
}

// LunchBetween is the part of lunchtime, in minutes, between two times of a day.
func (s Schedule) LunchBetween(day time.Time, start, end int) int {
	if s.LunchFor(day) == 0 {
		return 0
	}
	from, to, err := ClockSpan(s.LunchStart, s.LunchEnd)
	if err != nil {
		return 0 // a night shift's lunch
	}
	return max(0, min(end, to)-max(start, from))
}
