package tracker

import (
	"fmt"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// AutoBreak, as the break minutes of ClockOut, takes the usual lunch off.
const AutoBreak = -1

// SetSchedule sets the hours per day and the lunch. Without it, the weekly goal
// is spread evenly.
func (t *Tracker) SetSchedule(s work.Schedule) {
	t.schedule = s
	t.weeklyGoal = s.WeeklyHours()
}

// Schedule is the newest plan, which may only start later. PlanOn has the one for
// a day.
func (t *Tracker) Schedule() work.Schedule { return t.schedule }

// StartBreak begins a break in the running session.
func (t *Tracker) StartBreak(kind storage.BreakKind, at time.Time) error {
	if kind != storage.BreakLunch && kind != storage.BreakOther {
		return fmt.Errorf("unknown kind of break: %q", kind)
	}
	session, open, err := t.openBreak()
	if err != nil {
		return err
	}
	if session == nil {
		return fmt.Errorf("start work before you take a break")
	}
	if open != nil {
		return fmt.Errorf("you are already on a break since %s", open.Start.Format("15:04"))
	}
	return t.db.SaveBreak(&storage.Break{SessionID: session.ID, Kind: kind, Start: at})
}

// EndBreak goes back to work. A break of less than half a minute was a slip and
// is dropped.
func (t *Tracker) EndBreak(at time.Time) error {
	session, open, err := t.openBreak()
	if err != nil {
		return err
	}
	if open == nil {
		return fmt.Errorf("you are not on a break")
	}
	return t.endBreak(session, open, at)
}

func (t *Tracker) endBreak(session *storage.WorkSession, b *storage.Break, end time.Time) error {
	b.End = &end
	parts, err := t.splitAtLunch(session, *b)
	if err != nil {
		return err
	}
	if err := t.db.DeleteBreak(b.ID); err != nil {
		return err
	}
	return t.saveBreaks(parts)
}

// saveBreaks leaves out anything under half a minute, which was a slip.
func (t *Tracker) saveBreaks(breaks []storage.Break) error {
	for i := range breaks {
		if breaks[i].Minutes() < 1 {
			continue
		}
		if err := t.db.SaveBreak(&breaks[i]); err != nil {
			return err
		}
	}
	return nil
}

// splitAtLunch makes the part of a break that falls into lunchtime count as
// lunch, as far as lunch is still owed. Otherwise a break at noon would be taken
// off next to the lunch that nobody clocked.
func (t *Tracker) splitAtLunch(session *storage.WorkSession, b storage.Break) ([]storage.Break, error) {
	if b.Kind == storage.BreakLunch {
		return []storage.Break{b}, nil
	}
	due, err := t.LunchDue(session)
	if err != nil {
		return nil, err
	}
	breaks, err := t.db.GetBreaks(session.ID)
	if err != nil {
		return nil, err
	}
	clocked, other := storage.BreakMinutes(breaks)
	owed := due.Minutes - clocked
	if session.EndTime != nil {
		owed = session.BreakMinutes - other - clocked
	}

	start, end := due.From, due.From.Add(time.Duration(due.Minutes)*time.Minute)
	if start.Before(b.Start) {
		start = b.Start
	}
	if end.After(*b.End) {
		end = *b.End
	}
	if latest := start.Add(time.Duration(owed) * time.Minute); end.After(latest) {
		end = latest
	}
	if end.Sub(start) < time.Minute {
		return []storage.Break{b}, nil
	}
	part := func(kind storage.BreakKind, from, to time.Time) storage.Break {
		return storage.Break{SessionID: b.SessionID, Kind: kind, Start: from, End: &to}
	}
	return []storage.Break{
		part(storage.BreakOther, b.Start, start), part(storage.BreakLunch, start, end), part(storage.BreakOther, end, *b.End),
	}, nil
}

func (t *Tracker) openBreak() (*storage.WorkSession, *storage.Break, error) {
	session, err := t.db.GetActiveSession()
	if err != nil || session == nil {
		return nil, nil, err
	}
	breaks, err := t.db.GetBreaks(session.ID)
	if err != nil {
		return nil, nil, err
	}
	for i := range breaks {
		if breaks[i].End == nil {
			return session, &breaks[i], nil
		}
	}
	return session, nil, nil
}

// AddBreak records a break that wasn't clocked. Lunch can only be added while the
// session runs, because it is a number on an ended one.
func (t *Tracker) AddBreak(session *storage.WorkSession, kind storage.BreakKind, start, end, now time.Time) error {
	if kind != storage.BreakLunch {
		kind = storage.BreakOther
	} else if session.EndTime != nil {
		return fmt.Errorf("that entry has ended, so change its minutes of lunch instead")
	}
	sessionEnd := now
	if session.EndTime != nil {
		sessionEnd = *session.EndTime
	}
	if !end.After(start) {
		return fmt.Errorf("the break must end after it starts")
	}
	if start.Before(session.StartTime.Truncate(time.Minute)) || end.After(sessionEnd) {
		return fmt.Errorf("the break must be between %s and %s", session.StartTime.Format("15:04"), sessionEnd.Format("15:04"))
	}
	breaks, err := t.db.GetBreaks(session.ID)
	if err != nil {
		return err
	}
	for _, b := range breaks {
		otherStart, otherEnd := b.Start.Truncate(time.Minute), now
		if b.End != nil {
			otherEnd = b.End.Truncate(time.Minute)
		}
		if start.Before(otherEnd) && otherStart.Before(end) {
			return fmt.Errorf("that overlaps the break at %s", b.Start.Format("15:04"))
		}
	}

	added := storage.Break{SessionID: session.ID, Kind: kind, Start: start, End: &end}
	parts, err := t.splitAtLunch(session, added)
	if err != nil {
		return err
	}
	if session.EndTime != nil {
		_, other := storage.BreakMinutes(parts)
		total := session.BreakMinutes + other
		if time.Duration(total)*time.Minute > session.EndTime.Sub(session.StartTime) {
			return fmt.Errorf("lunch and breaks can't be longer than the time at work")
		}
		session.BreakMinutes = total
		if err := t.saveEdited(session); err != nil {
			return err
		}
	}
	return t.saveBreaks(parts)
}

// DeleteBreak removes a break, so that its time counts as work again. Lunch
// itself is a number on an ended session and is changed there.
func (t *Tracker) DeleteBreak(id string) error {
	b, err := t.db.GetBreak(id)
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("that break no longer exists")
	}
	session, err := t.db.GetSessionByID(b.SessionID)
	if err != nil {
		return err
	}
	if session.EndTime != nil && b.Kind == storage.BreakOther {
		session.BreakMinutes = max(0, session.BreakMinutes-b.Minutes())
		if err := t.saveEdited(session); err != nil {
			return err
		}
	}
	return t.db.DeleteBreak(id)
}

func (t *Tracker) saveEdited(session *storage.WorkSession) error {
	if err := t.db.UpdateSession(session); err != nil {
		return err
	}
	return t.db.MarkSessionChanged(session.ID, storage.SessionEdited)
}

// closeSession sets the end of a session and what to take off: the lunch, or
// AutoBreak for the usual one, and the breaks that were clocked.
func (t *Tracker) closeSession(session *storage.WorkSession, end time.Time, lunch int) error {
	breaks, err := t.endBreaksAt(session, end)
	if err != nil {
		return err
	}
	if lunch < 0 {
		due, err := t.LunchDue(session)
		if err != nil {
			return err
		}
		lunch = due.At(end, breaks)
	}
	t.finish(session, end, lunch, breaks)
	return nil
}

// EndSession ends a session and saves it. Lunch is taken off as LunchDue says,
// with its length replaced by lunch unless that is negative.
func (t *Tracker) EndSession(session *storage.WorkSession, end time.Time, lunch int) error {
	breaks, err := t.endBreaksAt(session, end)
	if err != nil {
		return err
	}
	due, err := t.LunchDue(session)
	if err != nil {
		return err
	}
	if lunch >= 0 {
		due.Minutes = lunch
	}
	t.finish(session, end, due.At(end, breaks), breaks)
	return t.db.UpdateSession(session)
}

func (t *Tracker) finish(session *storage.WorkSession, end time.Time, lunch int, breaks []storage.Break) {
	clocked, other := storage.BreakMinutes(breaks)
	present := int(end.Sub(session.StartTime).Minutes())
	session.EndTime = &end
	// Never let lunch push a short session below zero hours.
	session.BreakMinutes = min(max(lunch, clocked)+other, max(0, present))
}

// endBreaksAt ends a break that is still going on when the session ends.
func (t *Tracker) endBreaksAt(session *storage.WorkSession, end time.Time) ([]storage.Break, error) {
	breaks, err := t.db.GetBreaks(session.ID)
	if err != nil {
		return nil, err
	}
	for i := range breaks {
		b := &breaks[i]
		switch {
		case b.End != nil && b.End.After(end.Add(time.Minute)):
			return nil, fmt.Errorf("there is a break until %s, after that end time", b.End.Format("15:04"))
		case b.End == nil && !b.Start.Before(end):
			err = t.db.DeleteBreak(b.ID)
		case b.End == nil:
			err = t.endBreak(session, b, end)
		}
		if err != nil {
			return nil, err
		}
	}
	return t.db.GetBreaks(session.ID)
}

// Lunch is what a session has to take off. The part that isn't clocked comes off
// the work after From, so hours before lunchtime are never short.
type Lunch struct {
	Minutes int
	From    time.Time
}

// At is the lunch to take off a session that ends at end.
func (l Lunch) At(end time.Time, breaks []storage.Break) int {
	clocked, _ := storage.BreakMinutes(breaks)
	worked := end.Sub(l.From)
	for _, b := range breaks {
		if b.End == nil || !b.End.After(l.From) {
			continue
		}
		start := b.Start
		if start.Before(l.From) {
			start = l.From
		}
		worked -= b.End.Sub(start)
	}
	return clocked + max(0, min(l.Minutes-clocked, int(worked.Minutes())))
}

// LunchDue is the day's lunch, unless an earlier session or a pause that day
// already had it.
func (t *Tracker) LunchDue(session *storage.WorkSession) (Lunch, error) {
	sameDay, err := t.db.GetSessionsInRange(session.StartTime, session.StartTime)
	if err != nil {
		return Lunch{}, err
	}
	usual := t.PlanOn(session.StartTime).LunchFor(session.StartTime)
	left := usual
	first := session.StartTime
	var lastEnd time.Time
	for _, s := range sameDay {
		if s.StartTime.Format("2006-01-02") != session.StartTime.Format("2006-01-02") || s.StartTime.After(session.StartTime) {
			continue
		}
		if s.StartTime.Before(first) {
			first = s.StartTime
		}
		if !lastEnd.IsZero() && s.StartTime.Sub(lastEnd) >= time.Duration(usual)*time.Minute {
			left = 0
		}
		if s.EndTime == nil || s.ID == session.ID {
			continue
		}
		breaks, err := t.db.GetBreaks(s.ID)
		if err != nil {
			return Lunch{}, err
		}
		_, other := storage.BreakMinutes(breaks)
		left -= max(0, s.BreakMinutes-other)
		lastEnd = *s.EndTime
	}
	from := t.PlanOn(first).LunchFrom(first)
	if from.Before(session.StartTime) {
		from = session.StartTime
	}
	return Lunch{Minutes: max(0, left), From: from}, nil
}
