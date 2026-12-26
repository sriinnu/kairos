// Package browser answers the Kairos browser extension over native messaging.
package browser

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/kairos/internal/backup"
	"github.com/kairos/internal/report"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
)

// Service reads and writes work sessions for the extension.
type Service struct {
	db      *storage.Database
	tracker *tracker.Tracker
	now     func() time.Time

	saveSchedule func(work.Schedule) error

	backups       *backup.Backups
	backupProblem string

	transfer transferState
}

func NewService(db *storage.Database, tracker *tracker.Tracker, loc *time.Location, saveSchedule func(work.Schedule) error) *Service {
	return &Service{
		db:           db,
		tracker:      tracker,
		saveSchedule: saveSchedule,
		// Kairos stores whole seconds.
		now: func() time.Time { return time.Now().In(loc).Truncate(time.Second) },
	}
}

// Active is the session that is still open.
type Active struct {
	ID    string    `json:"id"`
	Start time.Time `json:"start"`
	Today bool      `json:"today"`
	// LunchMinutes is the lunch this session needs. The part that isn't clocked is
	// taken off the work after LunchFrom.
	LunchMinutes int       `json:"lunchMinutes"`
	LunchFrom    time.Time `json:"lunchFrom"`
	Breaks       []Break   `json:"breaks"`
	Project      string    `json:"project"`
	// OnBreakSince is set while the last break is still going on.
	OnBreakSince *time.Time `json:"onBreakSince"`
}

// Status is what the popup shows first. The totals cover ended sessions only,
// with breaks taken off; the popup adds the running session itself so that it
// can tick without asking again.
type Status struct {
	Date         string  `json:"date"` // today, YYYY-MM-DD
	Active       *Active `json:"active"`
	TodaySeconds int64   `json:"todaySeconds"`
	WeekSeconds  int64   `json:"weekSeconds"`
	GoalSeconds  int64   `json:"goalSeconds"`
	// TargetSeconds is what has to be worked today, without lunch and leave.
	TargetSeconds int64     `json:"targetSeconds"`
	OnLeave       bool      `json:"onLeave"`  // the whole day
	Sessions      []Session `json:"sessions"` // today's
	Week          []WeekDay `json:"week"`
	WeekPlan      *WeekPlan `json:"weekPlan"`
	// Settings is the newest plan. SettingsFrom is its first day if that is still
	// to come or in this week.
	Settings     work.Schedule `json:"settings"`
	SettingsFrom string        `json:"settingsFrom"`
	Balance      *Balance      `json:"balance"`
	// UsualStart is when work usually begins, as HH:MM.
	UsualStart string `json:"usualStart"`
	// Projects lists recent project suggestions, newest first.
	Projects []string `json:"projects"`
	// LeaveTypes are the kinds of leave to choose from.
	LeaveTypes []LeaveType `json:"leaveTypes"`
	// LeaveTimes tells the pages that leave can have a start and an end. A Kairos
	// from before would take leave with times and no hours for a full day.
	LeaveTimes bool `json:"leaveTimes"`
	// Leave is today's, for counting it down while a session runs.
	Leave []Leave `json:"leave"`
	// BackupProblem says why there is no copy from today, if there is none.
	BackupProblem string `json:"backupProblem"`
	// IsNew asks for the first settings.
	IsNew  bool           `json:"isNew"`
	Format tracker.Format `json:"format"`
	// Limits is missing when no work time limits are followed.
	Limits *LimitStatus `json:"limits,omitempty"`
}

func (s *Service) Status() (*Status, error) {
	now := s.now()
	today, err := report.Build(s.db, now, now)
	if err != nil {
		return nil, err
	}
	week, weekDays, err := s.week(now)
	if err != nil {
		return nil, err
	}
	progress, err := s.tracker.GetWeekProgressForDate(now)
	if err != nil {
		return nil, err
	}
	status := &Status{
		Date:         dayKey(now),
		TodaySeconds: int64(today.Total().Worked.Seconds()),
		WeekSeconds:  int64(week.Total().Worked.Seconds()),
		GoalSeconds:  goalSeconds(progress),
		Sessions:     sessionsOf(today),
		Week:         weekDays,
		Settings:     s.tracker.Schedule(),
		LeaveTypes:   s.leaveTypes(),
		LeaveTimes:   true,
		Leave:        []Leave{},

		BackupProblem: s.backupProblem,
		Format:        s.tracker.Format(),
	}
	for _, e := range today.Leave {
		status.Leave = append(status.Leave, leaveOf(e))
	}
	if status.WeekPlan, err = s.weekPlan(now); err != nil {
		return nil, err
	}
	status.SettingsFrom = dayKey(report.WeekStart(now))
	if from := s.tracker.PlanFrom(); from.After(report.WeekStart(now)) {
		status.SettingsFrom = dayKey(from)
	}
	balance, err := s.tracker.Balance(now)
	if err != nil {
		return nil, err
	}
	status.Balance = balanceOf(balance)
	if status.UsualStart, err = s.usualStart(now); err != nil {
		return nil, err
	}
	if status.Limits, err = s.limitStatus(now, status.UsualStart); err != nil {
		return nil, err
	}
	if status.IsNew, err = s.tracker.IsNew(); err != nil {
		return nil, err
	}
	if status.Projects, err = s.db.Projects(); err != nil {
		return nil, err
	}
	// Older imports could store names too large for a browser reply.
	status.Projects = slices.DeleteFunc(status.Projects, func(name string) bool { return work.CheckProject(name) != nil })
	day := s.tracker.PlannedMinutes(now)
	leave := int(today.Total().Leave.Minutes())
	status.TargetSeconds = int64(max(0, day-leave)) * 60
	status.OnLeave = leave > 0 && leave >= day

	open, err := s.db.GetActiveSession()
	if err != nil || open == nil {
		return status, err
	}
	lunch, err := s.tracker.LunchDue(open)
	if err != nil {
		return nil, err
	}
	breaks, err := s.db.GetBreaks(open.ID)
	if err != nil {
		return nil, err
	}
	status.Active = &Active{
		ID:           open.ID,
		Start:        open.StartTime,
		Today:        dayKey(open.StartTime) == dayKey(now),
		Breaks:       breaksOf(breaks),
		LunchMinutes: lunch.Minutes,
		LunchFrom:    lunch.From,
	}
	if work.CheckProject(open.Project) == nil {
		status.Active.Project = open.Project
	}
	for _, b := range breaks {
		if b.End == nil {
			status.Active.OnBreakSince = &b.Start
		}
	}
	return status, nil
}

// Start opens a session now, or at an earlier time today given as HH:MM.
func (s *Service) Start(at, project string) error {
	open, err := s.db.GetActiveSession()
	if err != nil {
		return err
	}
	if open != nil {
		return fmt.Errorf("a session is already running since %s", open.StartTime.Format("Mon 15:04"))
	}

	now := s.now()
	start := now
	if at != "" {
		if start, err = timeOn(now, at); err != nil {
			return err
		}
		if start.After(now) {
			return fmt.Errorf("%s is still to come, so work can't have started then", at)
		}
		if err := s.checkOverlap("", start, now); err != nil {
			return err
		}
	}
	if project, err = s.tracker.ProjectName(project); err != nil {
		return err
	}
	return s.db.InsertSession(&storage.WorkSession{Date: start, StartTime: start, Project: project})
}

// SwitchProject goes on with another project from now on, or gives the whole
// running session that project.
func (s *Service) SwitchProject(id, project string, whole bool, lunchMinutes int) error {
	open, err := s.db.GetActiveSession()
	if err != nil {
		return err
	}
	if open == nil || open.ID != id {
		return fmt.Errorf("that session is no longer running")
	}
	if !whole {
		return s.tracker.SwitchProject(open, project, s.now(), lunchMinutes)
	}
	if project, err = s.tracker.ProjectName(project); err != nil {
		return err
	}
	return s.db.SetProject(open.ID, project)
}

// Stop ends the open session now, or at a time given as HH:MM. As in the CLI, a
// time before the start means the next day. A negative lunch means the usual one.
func (s *Service) Stop(id, at string, lunchMinutes int) error {
	open, err := s.db.GetActiveSession()
	if err != nil {
		return err
	}
	// The popup may be out of date if the CLI ended the session meanwhile.
	if open == nil || open.ID != id {
		return fmt.Errorf("that session is no longer running")
	}

	now := s.now()
	end := now
	if at != "" {
		if end, err = timeOn(open.StartTime, at); err != nil {
			return err
		}
		if end.Before(open.StartTime) {
			end = end.AddDate(0, 0, 1)
		}
		if end.After(now) {
			return fmt.Errorf("%s is still to come, so work can't have ended then", at)
		}
	}

	return s.tracker.EndSession(open, end, lunchMinutes)
}

// checkOverlap refuses times that would count the same hours twice. It compares
// whole minutes, because that is all the popup shows and accepts.
func (s *Service) checkOverlap(ownID string, start, end time.Time) error {
	sessions, err := s.db.GetSessionsInRange(start, end)
	if err != nil {
		return err
	}
	start, end = start.Truncate(time.Minute), end.Truncate(time.Minute)
	for _, other := range sessions {
		if other.ID == ownID {
			continue
		}
		otherStart, otherEnd := other.StartTime.Truncate(time.Minute), s.now()
		until := "now"
		if other.EndTime != nil {
			otherEnd = other.EndTime.Truncate(time.Minute)
			until = otherEnd.Format("15:04")
		}
		if start.Before(otherEnd) && otherStart.Before(end) {
			return fmt.Errorf("that overlaps the session from %s to %s", otherStart.Format("Mon 15:04"), until)
		}
	}
	return nil
}

// goalSeconds is what has to be worked this week. It goes through
// RemainingHours so that anything the tracker credits toward the goal, such as
// leave, lowers it here too.
func goalSeconds(week *tracker.WeekProgress) int64 {
	return max(0, int64(math.Round((week.RemainingHours+week.TotalHours)*3600)))
}

func dayKey(t time.Time) string { return t.Format("2006-01-02") }

// timeOn puts a clock time on a day. Some browsers send a time field with
// seconds, as 08:45:00; those are dropped.
func timeOn(day time.Time, clock string) (time.Time, error) {
	t, err := time.Parse("15:04", clock)
	if err != nil {
		t, err = time.Parse("15:04:05", clock)
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a time like 08:45", clock)
	}
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location()), nil
}

func (s *Service) parseDate(date string) (time.Time, error) {
	day, err := time.ParseInLocation("2006-01-02", date, s.db.Location())
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date", date)
	}
	return day, nil
}
