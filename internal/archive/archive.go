package archive

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// Archiver handles monthly data archival to markdown
type Archiver struct {
	db          *storage.Database
	historyPath string
	weeklyGoal  float64
}

// New creates a new Archiver
func New(db *storage.Database, historyPath string, weeklyGoal float64) *Archiver {
	if weeklyGoal <= 0 {
		weeklyGoal = work.WeeklyGoalHours
	}
	return &Archiver{
		db:          db,
		historyPath: historyPath,
		weeklyGoal:  weeklyGoal,
	}
}

// MonthSummary contains archived month data
type MonthSummary struct {
	Month         time.Time
	TotalHours    float64
	DaysWorked    int
	WeeklyGoal    float64
	Sessions      []SessionRecord
	WeekBreakdown map[int]float64
	Leave         []storage.LeaveEntry
	Breaks        []storage.Break
}

// SessionRecord is a simplified session for archive
type SessionRecord struct {
	Date         string
	StartTime    string
	EndTime      string // empty while it is still open
	Hours        float64
	BreakMinutes int
	Project      string
	Note         string
}

// removedMark is in the file of a month that is no longer in the database, so
// that the file is the only record of it.
const removedMark = "*Removed from the database: "

// ArchiveMonth exports a month's data to markdown and optionally cleans DB
func (a *Archiver) ArchiveMonth(year int, month time.Month, cleanDB bool) error {
	loc := a.db.Location()
	monthStart := time.Date(year, month, 1, 0, 0, 0, 0, loc)
	nextMonth := monthStart.AddDate(0, 1, 0)
	monthEnd := nextMonth.Add(-time.Second)

	overlapping, err := a.db.GetSessionsInRange(monthStart, monthEnd)
	if err != nil {
		return fmt.Errorf("failed to get sessions: %w", err)
	}
	// A night shift belongs to the month it starts in.
	var sessions []storage.WorkSession
	for _, s := range overlapping {
		if !s.StartTime.Before(monthStart) && s.StartTime.Before(nextMonth) {
			sessions = append(sessions, s)
		}
	}

	leave, err := a.db.GetLeaveInRange(monthStart, monthEnd)
	if err != nil {
		return fmt.Errorf("failed to get leave: %w", err)
	}

	if len(sessions) == 0 && len(leave) == 0 {
		return fmt.Errorf("no sessions found for %s %d", month, year)
	}

	filePath := filepath.Join(a.historyPath, fmt.Sprintf("%d-%02d.md", year, month))
	if old, err := os.ReadFile(filePath); err == nil && strings.Contains(string(old), removedMark) {
		return fmt.Errorf("%s holds sessions that are no longer in the database, so it isn't replaced. Rename it first to archive %s %d again",
			filePath, month, year)
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to read the earlier archive: %w", err)
	}

	summary := a.buildSummary(monthStart, sessions)
	summary.Leave = leave
	ids := make([]string, 0, len(sessions))
	for _, s := range sessions {
		if cleanDB && s.EndTime == nil {
			return fmt.Errorf("the session from %s was never ended, so nothing was removed. End it with \"kairos edit %s -e HH:MM\" or delete it first",
				s.StartTime.Format("2 Jan 15:04"), s.ID[:min(8, len(s.ID))])
		}
		breaks, err := a.db.GetBreaks(s.ID)
		if err != nil {
			return fmt.Errorf("failed to get breaks: %w", err)
		}
		summary.Breaks = append(summary.Breaks, breaks...)
		ids = append(ids, s.ID)
	}

	markdown := a.generateMarkdown(summary)

	if err := os.MkdirAll(a.historyPath, 0755); err != nil {
		return fmt.Errorf("failed to create history directory: %w", err)
	}
	if !cleanDB || len(ids) == 0 {
		return writeFile(filePath, markdown)
	}

	// Leave stays in the database, because yearly totals need it. The mark is
	// written first, so that the file is never without it once the sessions are gone.
	marked := markdown + fmt.Sprintf("\n%s%s*\n", removedMark, time.Now().In(loc).Format("2006-01-02 15:04"))
	if err := writeFile(filePath, marked); err != nil {
		return err
	}
	if err := a.db.DeleteSessions(ids); err != nil {
		return errors.Join(fmt.Errorf("failed to clean database: %w", err), writeFile(filePath, markdown))
	}
	return nil
}

// writeFile replaces a file at once, so that it is never half written.
func writeFile(path, content string) error {
	part := path + ".part"
	defer os.Remove(part)
	if err := os.WriteFile(part, []byte(content), 0644); err != nil {
		return fmt.Errorf("failed to write archive: %w", err)
	}
	if err := os.Rename(part, path); err != nil {
		return fmt.Errorf("failed to write archive: %w", err)
	}
	return nil
}

func (a *Archiver) buildSummary(monthStart time.Time, sessions []storage.WorkSession) *MonthSummary {
	summary := &MonthSummary{
		Month:         monthStart,
		WeeklyGoal:    a.weeklyGoal,
		Sessions:      make([]SessionRecord, 0, len(sessions)),
		WeekBreakdown: make(map[int]float64),
	}

	daysWorked := make(map[string]bool)

	for _, s := range sessions {
		if s.EndTime == nil {
			// Shown, but not counted
			summary.Sessions = append(summary.Sessions, SessionRecord{
				Date:      s.Date.Format("2006-01-02"),
				StartTime: s.StartTime.Format("15:04"),
				Project:   s.Project,
				Note:      s.Note,
			})
			continue
		}

		hours := s.EndTime.Sub(s.StartTime).Hours() - float64(s.BreakMinutes)/60.0
		summary.TotalHours += hours

		dayKey := s.Date.Format("2006-01-02")
		daysWorked[dayKey] = true

		_, week := s.Date.ISOWeek()
		summary.WeekBreakdown[week] += hours

		summary.Sessions = append(summary.Sessions, SessionRecord{
			Date:         s.Date.Format("2006-01-02"),
			StartTime:    s.StartTime.Format("15:04"),
			EndTime:      s.EndTime.Format("15:04"),
			Hours:        hours,
			BreakMinutes: s.BreakMinutes,
			Project:      s.Project,
			Note:         s.Note,
		})
	}

	summary.DaysWorked = len(daysWorked)
	return summary
}

func (a *Archiver) generateMarkdown(summary *MonthSummary) string {
	var sb strings.Builder

	// Header
	sb.WriteString(fmt.Sprintf("# %s\n\n", summary.Month.Format("January 2006")))

	// Summary stats
	sb.WriteString("## Summary\n\n")
	sb.WriteString(fmt.Sprintf("| Metric | Value |\n"))
	sb.WriteString(fmt.Sprintf("|--------|-------|\n"))
	sb.WriteString(fmt.Sprintf("| Total Hours | %.2f |\n", summary.TotalHours))
	sb.WriteString(fmt.Sprintf("| Days Worked | %d |\n", summary.DaysWorked))
	sb.WriteString(fmt.Sprintf("| Daily Average | %.2f |\n", summary.TotalHours/float64(max(summary.DaysWorked, 1))))
	sb.WriteString(fmt.Sprintf("| Weekly Goal | %.2f |\n", summary.WeeklyGoal))
	leaveHours := 0.0
	for _, e := range summary.Leave {
		leaveHours += e.Hours()
	}
	if leaveHours > 0 {
		sb.WriteString(fmt.Sprintf("| Leave Hours | %.2f |\n", leaveHours))
	}
	sb.WriteString("\n")

	// Week breakdown
	sb.WriteString("## Weekly Breakdown\n\n")
	sb.WriteString("| Week | Hours |\n")
	sb.WriteString("|------|-------|\n")

	weeks := make([]int, 0, len(summary.WeekBreakdown))
	for w := range summary.WeekBreakdown {
		weeks = append(weeks, w)
	}
	sort.Ints(weeks)

	for _, w := range weeks {
		sb.WriteString(fmt.Sprintf("| W%d | %.2f |\n", w, summary.WeekBreakdown[w]))
	}
	sb.WriteString("\n")

	// Session details
	sb.WriteString("## Sessions\n\n")
	sb.WriteString("| Date | Start | End | Hours | Break | Project | Note |\n")
	sb.WriteString("|------|-------|-----|-------|-------|---------|------|\n")

	for _, s := range summary.Sessions {
		if s.EndTime == "" {
			sb.WriteString(fmt.Sprintf("| %s | %s | not ended | | | %s | %s |\n", s.Date, s.StartTime, cell(s.Project), cell(s.Note)))
			continue
		}
		sb.WriteString(fmt.Sprintf("| %s | %s | %s | %.2f | %dm | %s | %s |\n",
			s.Date, s.StartTime, s.EndTime, s.Hours, s.BreakMinutes, cell(s.Project), cell(s.Note)))
	}
	sb.WriteString("\n")

	if len(summary.Breaks) > 0 {
		sb.WriteString("## Breaks\n\n| Date | Start | End | Kind |\n|------|-------|-----|------|\n")
		for _, b := range summary.Breaks {
			end := "not ended"
			if b.End != nil {
				end = b.End.Format("15:04")
			}
			kind := "Break"
			if b.Kind == storage.BreakLunch {
				kind = "Lunch"
			}
			sb.WriteString(fmt.Sprintf("| %s | %s | %s | %s |\n", b.Start.Format("2006-01-02"), b.Start.Format("15:04"), end, kind))
		}
		sb.WriteString("\n")
	}

	if len(summary.Leave) > 0 {
		sb.WriteString("## Leave\n\n| Date | Type | Time | Hours | Note |\n|------|------|------|-------|------|\n")
		for _, e := range summary.Leave {
			when := ""
			if e.Timed() {
				when = e.Start + " - " + e.End
			}
			sb.WriteString(fmt.Sprintf("| %s | %s | %s | %.2f | %s |\n", e.Date.Format("2006-01-02"), e.Type.Label(), when, e.Hours(), cell(e.Note)))
		}
		sb.WriteString("\n")
	}

	// Footer
	sb.WriteString(fmt.Sprintf("---\n*Archived: %s*\n", time.Now().In(a.db.Location()).Format("2006-01-02 15:04")))

	return sb.String()
}

// cell keeps text in one cell of a table.
func cell(text string) string {
	return strings.NewReplacer("|", "\\|", "\r\n", " ", "\n", " ", "\r", " ").Replace(text)
}

// AutoArchivePastMonths archives all complete months older than current
func (a *Archiver) AutoArchivePastMonths() ([]string, error) {
	loc := a.db.Location()
	now := time.Now().In(loc)
	currentMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)

	// Get oldest session date
	oldestDate, err := a.db.GetOldestSessionDate()
	if err != nil {
		return nil, err
	}
	if oldestDate == nil {
		return nil, nil // No sessions
	}

	var archived []string
	monthStart := time.Date(oldestDate.Year(), oldestDate.Month(), 1, 0, 0, 0, 0, loc)

	// Archive each month before current
	for monthStart.Before(currentMonth) {
		filename := fmt.Sprintf("%d-%02d.md", monthStart.Year(), monthStart.Month())
		filePath := filepath.Join(a.historyPath, filename)

		// Skip if already archived
		if _, err := os.Stat(filePath); err == nil {
			monthStart = monthStart.AddDate(0, 1, 0)
			continue
		}

		err := a.ArchiveMonth(monthStart.Year(), monthStart.Month(), false)
		if err != nil {
			// Skip months with no data
			if strings.Contains(err.Error(), "no sessions found") {
				monthStart = monthStart.AddDate(0, 1, 0)
				continue
			}
			return archived, err
		}

		archived = append(archived, filename)
		monthStart = monthStart.AddDate(0, 1, 0)
	}

	return archived, nil
}

// ListArchives returns list of archived months
func (a *Archiver) ListArchives() ([]string, error) {
	entries, err := os.ReadDir(a.historyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var archives []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			archives = append(archives, e.Name())
		}
	}

	sort.Strings(archives)
	return archives, nil
}

// ReadArchive reads a specific month's archive
func (a *Archiver) ReadArchive(year int, month time.Month) (string, error) {
	filename := fmt.Sprintf("%d-%02d.md", year, month)
	filePath := filepath.Join(a.historyPath, filename)

	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("archive not found: %s", filename)
	}

	return string(data), nil
}

// GetHistoryContext returns summarized history for AI context
func (a *Archiver) GetHistoryContext(monthsBack int) (string, error) {
	archives, err := a.ListArchives()
	if err != nil {
		return "", err
	}

	if len(archives) == 0 {
		return "", nil
	}

	// Get last N archives
	start := len(archives) - monthsBack
	if start < 0 {
		start = 0
	}

	var sb strings.Builder
	sb.WriteString("HISTORICAL DATA:\n")

	for _, archive := range archives[start:] {
		content, err := os.ReadFile(filepath.Join(a.historyPath, archive))
		if err != nil {
			continue
		}

		// Extract just the summary section
		lines := strings.Split(string(content), "\n")
		inSummary := false
		for _, line := range lines {
			if strings.HasPrefix(line, "# ") {
				sb.WriteString(fmt.Sprintf("\n%s:\n", strings.TrimPrefix(line, "# ")))
			}
			if strings.HasPrefix(line, "## Summary") {
				inSummary = true
				continue
			}
			if strings.HasPrefix(line, "## Weekly") {
				inSummary = false
			}
			if inSummary && strings.HasPrefix(line, "| ") && !strings.HasPrefix(line, "| Metric") && !strings.HasPrefix(line, "|--") {
				sb.WriteString(fmt.Sprintf("  %s\n", line))
			}
		}
	}

	return sb.String(), nil
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
