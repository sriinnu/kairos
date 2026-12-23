package work

import "time"

// What Kairos uses until the person chooses their own hours in Settings or with
// "kairos setup". They are the usual ones in Austria.
const (
	WeeklyGoalHours     = 38.5
	DefaultBreakMinutes = 30
	FridayBreakMinutes  = 0
	WorkDaysPerWeek     = 5
	DailyTargetHours    = WeeklyGoalHours / WorkDaysPerWeek
)

// GetBreakMinutesForDay returns the appropriate break time based on the day of week
func GetBreakMinutesForDay(t time.Time) int {
	if t.Weekday() == time.Friday {
		return FridayBreakMinutes
	}
	return DefaultBreakMinutes
}

// IsWorkDay returns true if the given day is a standard work day (Mon-Fri)
func IsWorkDay(t time.Time) bool {
	day := t.Weekday()
	return day >= time.Monday && day <= time.Friday
}

// RemainingWorkDaysInWeek returns how many work days are left in the current week
func RemainingWorkDaysInWeek(t time.Time) int {
	day := t.Weekday()
	if day == time.Saturday || day == time.Sunday {
		return 0
	}
	// Monday=1, Friday=5, so remaining = 5 - current + 1 (including today)
	return int(time.Friday) - int(day) + 1
}

// CalculateRequiredDailyHours calculates hours needed per remaining day to meet goal
func CalculateRequiredDailyHours(hoursWorked float64, remainingDays int) float64 {
	if remainingDays <= 0 {
		return 0
	}
	remaining := WeeklyGoalHours - hoursWorked
	if remaining <= 0 {
		return 0
	}
	return remaining / float64(remainingDays)
}
