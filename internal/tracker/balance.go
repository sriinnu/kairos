package tracker

import (
	"fmt"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

const balancePreference = "balance"

// maxOpening guards against minutes typed as hours.
const maxOpening = 5000 * time.Hour

// balanceStart is where the overtime balance begins.
type balanceStart struct {
	Since   string `json:"since"`   // YYYY-MM-DD
	Minutes int    `json:"minutes"` // carried over from before
	// Seconds is the same exactly, when it isn't whole minutes.
	Seconds *int64 `json:"seconds,omitempty"`
	// Chosen is false while Since is only the week in which Kairos began to keep
	// a balance.
	Chosen bool `json:"chosen"`
}

func (s balanceStart) opening() time.Duration {
	if s.Seconds != nil {
		return time.Duration(*s.Seconds) * time.Second
	}
	return time.Duration(s.Minutes) * time.Minute
}

// Balance is the overtime so far: work and leave minus what was planned.
type Balance struct {
	Since   time.Time
	Opening time.Duration // carried over from before Since
	Total   time.Duration // at the end of the last of Days
	Days    []BalanceDay
	// Empty counts days that had planned hours but have nothing recorded.
	Empty int
}

// BalanceDay is one day that is over.
type BalanceDay struct {
	Date    time.Time
	Planned time.Duration
	Change  time.Duration
	Total   time.Duration
	Empty   bool
}

// startBalance begins the balance this week when there is none yet. Going further
// back is up to the person, because days that were never recorded count as minus.
func (t *Tracker) startBalance(now time.Time) error {
	var start balanceStart
	found, err := t.db.GetPreference(balancePreference, &start)
	if err != nil || found {
		return err
	}
	return t.db.SetPreference(balancePreference, balanceStart{Since: getWeekStart(now).Format("2006-01-02")})
}

// SetBalance starts the balance on a day with the hours from before.
func (t *Tracker) SetBalance(since time.Time, opening time.Duration, now time.Time) error {
	if since.After(now) {
		return fmt.Errorf("the balance can't start in the future")
	}
	if opening > maxOpening || opening < -maxOpening {
		return fmt.Errorf("the balance from before is more than %d hours", int(maxOpening.Hours()))
	}
	start := balanceStart{Since: since.Format("2006-01-02"), Minutes: int(opening.Minutes()), Chosen: true}
	if opening%time.Minute != 0 {
		seconds := int64(opening / time.Second)
		start.Seconds = &seconds
	}
	return t.db.SetPreference(balancePreference, start)
}

// Balance adds up every day before today. Today is left out until it is over,
// and so is a day with a session that was never ended.
func (t *Tracker) Balance(now time.Time) (*Balance, error) {
	return t.balanceBefore(dateOnly(now, t.db.Location()))
}

func (t *Tracker) balanceBefore(end time.Time) (*Balance, error) {
	loc := t.db.Location()
	start := balanceStart{Since: getWeekStart(end).Format("2006-01-02")}
	if _, err := t.db.GetPreference(balancePreference, &start); err != nil {
		return nil, err
	}
	since, err := time.ParseInLocation("2006-01-02", start.Since, loc)
	if err != nil {
		return nil, err
	}
	b := &Balance{Since: since, Opening: start.opening()}
	b.Total = b.Opening
	last := end.AddDate(0, 0, -1)
	if last.Before(since) {
		return b, nil
	}

	sessions, err := t.db.GetSessionsInRange(since, last)
	if err != nil {
		return nil, err
	}
	leave, err := t.leaveSummary(since, last)
	if err != nil {
		return nil, err
	}
	worked := make(map[string]time.Duration)
	open := make(map[string]bool)
	for _, s := range sessions {
		key := s.StartTime.Format("2006-01-02")
		if s.EndTime == nil {
			open[key] = true
			continue
		}
		worked[key] += s.EndTime.Sub(s.StartTime) - time.Duration(s.BreakMinutes)*time.Minute
	}
	credit := t.creditByDay(leave.Leave, func(kind work.LeaveType) bool {
		// Time off uses up overtime. Vacation and sick leave don't.
		return kind != work.LeaveTimeOff && t.LeaveCounts(kind)
	})
	onLeave := make(map[string]bool)
	shortened := make(map[string]bool)
	for _, e := range leave.Leave {
		onLeave[e.Date.Format("2006-01-02")] = true
		if e.Minutes < e.Booked {
			shortened[e.Date.Format("2006-01-02")] = true
		}
	}

	started := start.Chosen
	for day := since; !day.After(last); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		done, recorded := worked[key]
		recorded = recorded || onLeave[key]
		// Someone who starts using Kairos on a Wednesday isn't behind since Monday.
		started = started || recorded || open[key]
		if !started || open[key] {
			continue
		}
		planned := time.Duration(t.PlannedMinutes(day)) * time.Minute
		entry := BalanceDay{Date: day, Planned: planned, Empty: planned > 0 && !recorded}
		entry.Change = done + time.Duration(credit[key])*time.Minute - planned
		// Leave is kept in minutes and work in seconds. Together they fill the day.
		if shortened[key] && entry.Change.Abs() < time.Minute {
			entry.Change = 0
		}
		b.Total += entry.Change
		entry.Total = b.Total
		if entry.Empty {
			b.Empty++
		}
		b.Days = append(b.Days, entry)
	}
	return b, nil
}

// creditByDay is the leave in minutes that counts as worked. A day of leave can't
// be worth more than what was planned for it.
func (t *Tracker) creditByDay(leave []storage.LeaveEntry, counts func(work.LeaveType) bool) map[string]int {
	credit := make(map[string]int)
	for _, e := range leave {
		if counts(e.Type) {
			key := e.Date.Format("2006-01-02")
			credit[key] = min(credit[key]+e.Minutes, t.PlannedMinutes(e.Date))
		}
	}
	return credit
}

// CarryBalance makes the balance start on the day until, with everything from
// before it as opening hours, and settles the leave from the day from up to then.
// The sessions of those days can then be deleted. Leave before them stays as it is,
// because it still has its sessions and would be lowered by them a second time.
func (t *Tracker) CarryBalance(from, until time.Time) error {
	save, err := t.CarriedBalance(from, until)
	if err != nil {
		return err
	}
	return save()
}

// CarriedBalance works out what CarryBalance saves, to save it later.
func (t *Tracker) CarriedBalance(from, until time.Time) (save func() error, err error) {
	until = dateOnly(until, t.db.Location())
	b, err := t.balanceBefore(until)
	if err != nil {
		return nil, err
	}
	leave, err := t.db.GetLeaveInRange(dateOnly(from, t.db.Location()), until.AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}
	return func() error {
		if err := t.db.SettleLeave(leave); err != nil {
			return err
		}
		if !b.Since.Before(until) {
			return nil
		}
		return t.SetBalance(until, b.Total, until)
	}, nil
}
