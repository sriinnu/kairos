package work

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// DefaultDailyHours goes with a 38.5-hour week: four days of 8.25 hours
	// leave 5.5 for Friday.
	DefaultDailyHours = 8.25

	DefaultLunchStart = "12:00"
	DefaultLunchEnd   = "12:30"

	// LatestLunchAfter is the longest anyone works without lunch. It decides on
	// days that start after the usual lunchtime or very early.
	LatestLunchAfter = 6 * time.Hour

	maxLunchMinutes = 240
)

// Schedule is what is planned for each day of a normal week.
type Schedule struct {
	Days       [7]DayPlan `json:"days"`       // Monday first
	LunchStart string     `json:"lunchStart"` // HH:MM
	LunchEnd   string     `json:"lunchEnd"`
}

// DayPlan is the hours to work on a weekday, without lunch, and whether lunch is
// taken off. A free day has no hours.
type DayPlan struct {
	Hours float64 `json:"hours"`
	Lunch bool    `json:"lunch"`
}

// EvenSchedule spreads the hours evenly over Monday to Friday.
func EvenSchedule(weeklyHours float64) Schedule {
	return NewSchedule(weeklyHours, weeklyHours/WorkDaysPerWeek)
}

// NewSchedule plans the same hours from Monday to Thursday and the rest of the
// week on Friday, with lunch on every day but Friday.
func NewSchedule(weeklyHours, dailyHours float64) Schedule {
	s := Schedule{LunchStart: DefaultLunchStart, LunchEnd: DefaultLunchEnd}
	for i := range s.Days {
		s.Days[i].Lunch = i != 4
		if i < 4 {
			s.Days[i].Hours = dailyHours
		}
	}
	s.Days[4].Hours = math.Round((weeklyHours-4*dailyHours)*10000) / 10000
	return s
}

// WeeklyHours is the whole week's plan.
func (s Schedule) WeeklyHours() float64 {
	total := 0.0
	for _, day := range s.Days {
		total += day.Hours
	}
	return total
}

// Validate reports a setting that can't be right.
func (s Schedule) Validate() error {
	for i, day := range s.Days {
		if !(day.Hours >= 0 && day.Hours <= 24) {
			return fmt.Errorf("%s must have between 0 and 24 hours", weekday(i))
		}
	}
	if s.WeeklyHours() <= 0 {
		return fmt.Errorf("at least one day needs hours")
	}
	for _, clock := range []string{s.LunchStart, s.LunchEnd} {
		if _, err := time.Parse("15:04", clock); err != nil {
			return fmt.Errorf("lunch needs times like 12:00")
		}
	}
	if minutes := s.lunchMinutes(); minutes == 0 || minutes > maxLunchMinutes {
		return fmt.Errorf("lunch must end after it starts, within %d hours", maxLunchMinutes/60)
	}
	return nil
}

func (s Schedule) plan(day time.Time) DayPlan { return s.Days[(int(day.Weekday())+6)%7] }

func weekday(i int) time.Weekday { return time.Weekday((i + 1) % 7) }

// DayMinutes is what has to be worked on a day, without lunch.
func (s Schedule) DayMinutes(day time.Time) int {
	return int(math.Round(s.plan(day).Hours * 60))
}

// lunchMinutes is the length of lunch, which may run past midnight.
func (s Schedule) lunchMinutes() int {
	start, _ := time.Parse("15:04", s.LunchStart)
	end, _ := time.Parse("15:04", s.LunchEnd)
	return (int(end.Sub(start).Minutes()) + 24*60) % (24 * 60)
}

// LunchFor is the lunch on a day, in minutes.
func (s Schedule) LunchFor(day time.Time) int {
	if !s.plan(day).Lunch {
		return 0
	}
	return s.lunchMinutes()
}

// LunchFrom is when lunch is taken off for work that began at start: at the next
// lunchtime, or after LatestLunchAfter if that comes first.
func (s Schedule) LunchFrom(start time.Time) time.Time {
	latest := start.Add(LatestLunchAfter)
	clock, err := time.Parse("15:04", s.LunchStart)
	if err != nil {
		return latest
	}
	lunch := time.Date(start.Year(), start.Month(), start.Day(), clock.Hour(), clock.Minute(), 0, 0, start.Location())
	if !lunch.After(start) {
		lunch = lunch.AddDate(0, 0, 1) // a night shift
	}
	if lunch.Before(latest) {
		return lunch
	}
	return latest
}

// String describes the week in one line, such as
// "Mon-Thu 8.25h, Fri 5.5h | Lunch 12:00-12:30 (not Fri)".
func (s Schedule) String() string {
	var hours, noLunch []string
	for i := 0; i < 7; {
		last := i
		for last < 6 && s.Days[last+1].Hours == s.Days[i].Hours {
			last++
		}
		if s.Days[i].Hours > 0 {
			hours = append(hours, fmt.Sprintf("%s %gh", span(i, last), s.Days[i].Hours))
		}
		i = last + 1
	}
	for i, day := range s.Days {
		if day.Hours > 0 && !day.Lunch {
			noLunch = append(noLunch, weekday(i).String()[:3])
		}
	}
	lunch := fmt.Sprintf("Lunch %s-%s", s.LunchStart, s.LunchEnd)
	if len(noLunch) > 0 {
		lunch += fmt.Sprintf(" (not %s)", strings.Join(noLunch, ", "))
	}
	return strings.Join(hours, ", ") + " | " + lunch
}

func span(first, last int) string {
	name := weekday(first).String()[:3]
	if last > first {
		name += "-" + weekday(last).String()[:3]
	}
	return name
}
