package tracker

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// maxLeaveSpanDays guards against a mistyped year in a date range.
const maxLeaveSpanDays = 366

// SetLeaveTowardGoal chooses which leave types reduce the hours left to work.
// By default all of them do.
func (t *Tracker) SetLeaveTowardGoal(types []work.LeaveType) {
	t.creditedLeave = make(map[work.LeaveType]bool, len(types))
	for _, leaveType := range types {
		t.creditedLeave[leaveType] = true
	}
}

// LeaveCounts reports whether a leave type counts toward the weekly goal.
func (t *Tracker) LeaveCounts(leaveType work.LeaveType) bool {
	// The setting only knows the built-in types. Leave that someone added is a
	// day off like vacation.
	return t.creditedLeave[leaveType] || !leaveType.BuiltIn()
}

// FullDayMinutes is the length of a full day of leave: what would have been
// worked that day.
func (t *Tracker) FullDayMinutes(day time.Time) int {
	return t.PlannedMinutes(day)
}

// AddLeave records leave for every work day from start to end. Zero hours means
// full days; otherwise hours applies to each day. Weekends and holidays are skipped. Nothing
// is saved if any day would end up with more than a full day of leave.
func (t *Tracker) AddLeave(leaveType work.LeaveType, start, end time.Time, hours float64, note string) ([]storage.LeaveEntry, error) {
	return t.addLeave(storage.LeaveEntry{Type: leaveType, Note: note}, start, end, hours)
}

// AddTimedLeave records leave between two clock times of a day, such as a visit to
// the doctor from 09:00 to 10:30. Zero hours means all of that time but lunch.
func (t *Tracker) AddTimedLeave(leaveType work.LeaveType, day time.Time, from, to string, hours float64, note string) ([]storage.LeaveEntry, error) {
	start, end, err := work.ClockSpan(from, to)
	if err != nil {
		return nil, err
	}
	if hours == 0 {
		hours = float64(end-start-t.Schedule().LunchBetween(day, start, end)) / 60
	}
	if hours <= 0 {
		return nil, fmt.Errorf("that is only lunchtime, which isn't leave")
	}
	if hours*60 > float64(end-start)+0.5 {
		return nil, fmt.Errorf("%.2f hours don't fit between %s and %s", hours, from, to)
	}
	return t.addLeave(storage.LeaveEntry{Type: leaveType, Note: note, Start: from, End: to}, day, day, hours)
}

// addLeave saves an entry like the given one for every work day.
func (t *Tracker) addLeave(entry storage.LeaveEntry, start, end time.Time, hours float64) ([]storage.LeaveEntry, error) {
	loc := t.db.Location()
	start, end = dateOnly(start, loc), dateOnly(end, loc)
	if end.Before(start) {
		return nil, fmt.Errorf("end date %s is before start date %s", end.Format("2006-01-02"), start.Format("2006-01-02"))
	}
	if end.After(start.AddDate(0, 0, maxLeaveSpanDays)) {
		return nil, fmt.Errorf("leave cannot span more than a year; check the dates")
	}

	existing, err := t.db.GetBookedLeave(start, end)
	if err != nil {
		return nil, err
	}
	booked := make(map[string]int)
	for _, e := range existing {
		booked[e.Date.Format("2006-01-02")] += e.Minutes
		// Only a single day can have times.
		if entry.Timed() && e.Timed() && entry.Start < e.End && e.Start < entry.End {
			return nil, fmt.Errorf("that overlaps the leave from %s to %s", e.Start, e.End)
		}
	}

	var entries []storage.LeaveEntry
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		fullDay := t.FullDayMinutes(day)
		if fullDay == 0 {
			continue
		}
		minutes := fullDay
		if hours != 0 {
			minutes = int(math.Round(hours * 60))
			if !(hours > 0) || minutes < 1 || minutes > fullDay {
				return nil, fmt.Errorf("hours must be more than 0 and at most %.2f (a full day)", float64(fullDay)/60)
			}
		}
		key := day.Format("2006-01-02")
		if booked[key] > 0 && booked[key]+minutes > fullDay {
			return nil, fmt.Errorf("%s already has %.2fh of leave, so this would be more than a full day; nothing was saved", key, float64(booked[key])/60)
		}
		entry.Date, entry.Minutes, entry.FullDay = day, minutes, minutes == fullDay
		if entry.FullDay {
			entry.Start, entry.End = "", ""
		}
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no work days in that range; weekends and holidays don't need leave")
	}
	if err := t.db.InsertLeave(entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// LeaveDays converts an entry to days, so half a day's hours is 0.5.
func (t *Tracker) LeaveDays(e storage.LeaveEntry) float64 {
	if e.FullDay {
		return 1 - t.freePart(e.Date)
	}
	fullDay := t.FullDayMinutes(e.Date)
	if fullDay == 0 {
		return 0
	}
	return float64(e.Minutes) / float64(fullDay) * (1 - t.freePart(e.Date))
}

// LeaveSummary totals leave entries.
type LeaveSummary struct {
	Leave              []storage.LeaveEntry
	LeaveHours         float64 // all leave
	CreditedLeaveHours float64 // the part that counts toward the weekly goal
}

func (t *Tracker) leaveSummary(start, end time.Time) (LeaveSummary, error) {
	entries, err := t.db.GetLeaveInRange(start, end)
	if err != nil {
		return LeaveSummary{}, err
	}
	total, credited := 0, 0
	for _, e := range entries {
		total += e.Minutes
	}
	for _, minutes := range t.creditByDay(entries, t.LeaveCounts) {
		credited += minutes
	}
	return LeaveSummary{
		Leave:              entries,
		LeaveHours:         float64(total) / 60,
		CreditedLeaveHours: float64(credited) / 60,
	}, nil
}

// OnDay returns the leave on one calendar day.
func (s LeaveSummary) OnDay(day time.Time) []storage.LeaveEntry {
	var entries []storage.LeaveEntry
	for _, e := range s.Leave {
		if e.Date.Format("2006-01-02") == day.Format("2006-01-02") {
			entries = append(entries, e)
		}
	}
	return entries
}

// RemainingWorkDays counts the work days left in the week, including today,
// without days that are full-day leave.
func (p *WeekProgress) RemainingWorkDays(now time.Time) int {
	remaining := 0
	for day := now; ; day = day.AddDate(0, 0, 1) {
		if p.planned[day.Format("2006-01-02")] > 0 && !p.fullDayLeave(day) {
			remaining++
		}
		if day.AddDate(0, 0, 1).Weekday() == work.FirstDay() {
			return remaining
		}
	}
}

// fullDayLeave goes by what was booked: someone who works a little on a day of
// vacation doesn't have to finish the day.
func (p *WeekProgress) fullDayLeave(day time.Time) bool {
	booked := 0
	for _, e := range p.OnDay(day) {
		booked += e.Booked
	}
	return booked >= p.planned[day.Format("2006-01-02")]
}

// giveBack is the order in which leave is given back for work on the same day:
// vacation first, and a sick day last because nobody chose it. Hours of sick
// leave, such as a visit to the doctor, were away from work whatever else was
// worked, so they stay. So does all leave with clock times, apart from the part
// that was worked at that very time. ok is false for them.
func giveBack(e storage.LeaveEntry) (order int, ok bool) {
	if e.Timed() {
		return 0, false
	}
	switch e.Type {
	case work.LeaveVacation:
		return 0, true
	case work.LeaveTimeOff:
		return 2, true
	case work.LeaveSick:
		return 3, !e.Fixed
	}
	return 1, true
}

// usedLeave takes the hours that were worked off booked leave. Work and leave
// together never fill more than the planned day; work beyond it is overtime.
// A session that is still running counts once it has ended.
func (t *Tracker) usedLeave(entries []storage.LeaveEntry) ([]storage.LeaveEntry, error) {
	first, last := entries[0].Date, entries[0].Date
	days := make(map[string][]int)
	for i, e := range entries {
		if e.Date.Before(first) {
			first = e.Date
		}
		if e.Date.After(last) {
			last = e.Date
		}
		key := e.Date.Format("2006-01-02")
		days[key] = append(days[key], i)
	}
	sessions, err := t.db.GetSessionsInRange(first, last)
	if err != nil {
		return nil, err
	}
	worked := make(map[string]time.Duration)
	for i := range entries {
		both, err := t.workedDuring(entries[i], sessions)
		if err != nil {
			return nil, err
		}
		entries[i].Minutes -= min(entries[i].Minutes, both)
	}
	for _, s := range sessions {
		if s.EndTime != nil {
			worked[s.StartTime.Format("2006-01-02")] += s.EndTime.Sub(s.StartTime) - time.Duration(s.BreakMinutes)*time.Minute
		}
	}

	for key, indexes := range days {
		planned := t.PlannedMinutes(entries[indexes[0]].Date)
		// Leave on a day without planned hours was entered on purpose.
		if worked[key] <= 0 || planned == 0 {
			continue
		}
		left := planned - int(math.Round(worked[key].Minutes()))
		booked := 0
		var flexible []int
		for _, i := range indexes {
			if _, ok := giveBack(entries[i]); ok {
				flexible = append(flexible, i)
				booked += entries[i].Minutes
			} else {
				left -= entries[i].Minutes
			}
		}
		back := booked - max(0, left)
		slices.SortStableFunc(flexible, func(a, b int) int {
			first, _ := giveBack(entries[a])
			second, _ := giveBack(entries[b])
			return first - second
		})
		for _, i := range flexible {
			if part := min(back, entries[i].Minutes); part > 0 {
				entries[i].Minutes -= part
				entries[i].FullDay = false
				back -= part
			}
		}
	}
	return entries, nil
}

// workedDuring is how many minutes of leave with clock times have work at the same
// time, so that they don't count twice. Breaks that were clocked aren't work. Lunch
// that is only planned has no time of its own, so it can't be left out here.
func (t *Tracker) workedDuring(e storage.LeaveEntry, sessions []storage.WorkSession) (int, error) {
	if !e.Timed() {
		return 0, nil
	}
	start, end, err := work.ClockSpan(e.Start, e.End)
	if err != nil {
		return 0, err
	}
	at := func(minutes int) time.Time {
		return time.Date(e.Date.Year(), e.Date.Month(), e.Date.Day(), 0, minutes, 0, 0, e.Date.Location())
	}
	from, to := at(start), at(end)
	within := func(first, last time.Time) time.Duration {
		if first.Before(from) {
			first = from
		}
		if last.After(to) {
			last = to
		}
		return max(0, last.Sub(first))
	}
	var both time.Duration
	for _, s := range sessions {
		if s.EndTime == nil {
			continue
		}
		worked := within(s.StartTime, *s.EndTime)
		if worked == 0 {
			continue
		}
		breaks, err := t.db.GetBreaks(s.ID)
		if err != nil {
			return 0, err
		}
		for _, b := range breaks {
			if b.End != nil {
				worked -= within(b.Start, *b.End)
			}
		}
		both += max(0, worked)
	}
	// Starting work a few seconds before the full minute isn't an overlap.
	return int(both.Minutes()), nil
}

func dateOnly(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}
