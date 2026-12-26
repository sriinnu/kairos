package archive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

type fixture struct {
	*Archiver
	t *testing.T
}

func newFixture(t *testing.T) fixture {
	dir := t.TempDir()
	db, err := storage.New(filepath.Join(dir, "test.db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return fixture{New(db, filepath.Join(dir, "history"), 38.5), t}
}

func (f fixture) check(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

// add saves a session with times such as "2026-11-10 08:00"; an empty end leaves it open.
func (f fixture) add(id, start, end string) *storage.WorkSession {
	f.t.Helper()
	from, err := time.Parse("2006-01-02 15:04", start)
	f.check(err)
	s := &storage.WorkSession{ID: id, StartTime: from}
	if end != "" {
		to, err := time.Parse("2006-01-02 15:04", end)
		f.check(err)
		s.EndTime = &to
	}
	f.check(f.db.InsertSession(s))
	return s
}

func (f fixture) left() string {
	f.t.Helper()
	sessions, err := f.db.GetSessionsInRange(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	f.check(err)
	var ids []string
	for _, s := range sessions {
		ids = append(ids, s.ID)
	}
	return strings.Join(ids, " ")
}

func (f fixture) read() string {
	f.t.Helper()
	text, err := f.ReadArchive(2026, time.November)
	f.check(err)
	return text
}

func (f fixture) wantRows(text string, rows ...string) {
	f.t.Helper()
	for _, row := range rows {
		if !strings.Contains(text, row+"\n") {
			f.t.Errorf("missing %q in:\n%s", row, text)
		}
	}
}

func TestCleanKeepsEverythingInTheFile(t *testing.T) {
	f := newFixture(t)
	f.add("october", "2026-10-31 21:00", "2026-11-01 03:00")
	s := f.add("november", "2026-11-10 08:00", "2026-11-10 16:00")
	f.add("nightshift", "2026-11-30 21:00", "2026-12-01 03:00")
	s.Note = "A note | that is much longer than thirty characters, with ü and\na second line"
	s.Project, s.BreakMinutes = "Client A", 45
	f.check(f.db.UpdateSession(s))
	noon := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	for kind, start := range map[storage.BreakKind]time.Time{storage.BreakLunch: noon, storage.BreakOther: noon.Add(-2 * time.Hour)} {
		end := start.Add(15 * time.Minute)
		f.check(f.db.SaveBreak(&storage.Break{SessionID: s.ID, Kind: kind, Start: start, End: &end}))
	}
	leaveDay := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	f.check(f.db.InsertLeave([]storage.LeaveEntry{{Date: leaveDay, Type: work.LeaveSick, Minutes: 495}}))

	f.check(f.ArchiveMonth(2026, time.November, true))

	text := f.read()
	f.wantRows(text,
		`| 2026-11-10 | 08:00 | 16:00 | 7.25 | 45m | Client A | A note \| that is much longer than thirty characters, with ü and a second line |`,
		"| 2026-11-30 | 21:00 | 03:00 | 6.00 | 0m |  |  |",
		"| 2026-11-10 | 10:00 | 10:15 | Break |",
		"| 2026-11-10 | 12:00 | 12:15 | Lunch |",
		"| 2026-11-12 | Sick leave |  | 8.25 |  |",
		"| Total Hours | 13.25 |")
	if strings.Contains(text, "2026-10-31") {
		t.Error("October's night shift is in November's file")
	}
	if got := f.left(); got != "october" {
		t.Errorf("sessions left: %q, want only october", got)
	}
	leave, err := f.db.GetLeaveInRange(leaveDay, leaveDay)
	f.check(err)
	if len(leave) != 1 {
		t.Error("leave must stay in the database")
	}

	// The leave alone, or hours added later, must not replace the only record.
	if err := f.ArchiveMonth(2026, time.November, false); err == nil {
		t.Error("archiving again must be refused")
	}
	if f.read() != text {
		t.Error("the file was changed")
	}
}

func TestCleanRefusesOpenSession(t *testing.T) {
	f := newFixture(t)
	f.add("ended", "2026-11-10 08:00", "2026-11-10 16:00")
	f.add("forgotten", "2026-11-12 08:00", "")
	if err := f.ArchiveMonth(2026, time.November, true); err == nil {
		t.Fatal("a month with an open session must not be removed")
	}
	if got := f.left(); got != "ended forgotten" {
		t.Errorf("sessions left: %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.historyPath, "2026-11.md")); err == nil {
		t.Error("nothing should have been written")
	}

	f.check(f.ArchiveMonth(2026, time.November, false))
	f.wantRows(f.read(), "| 2026-11-12 | 08:00 | not ended | | |  |  |", "| Days Worked | 1 |")

	// Not removed from the database, so archiving again brings it up to date.
	f.add("later", "2026-11-13 08:00", "2026-11-13 10:00")
	f.check(f.ArchiveMonth(2026, time.November, false))
	f.wantRows(f.read(), "| Days Worked | 2 |")
}

func TestLiteralArchiveFields(t *testing.T) {
	f := newFixture(t)
	text := f.generateMarkdown(&MonthSummary{
		Sessions: []SessionRecord{{Note: "![badge](image)", Project: "[site](project)"}},
		Leave:    []storage.LeaveEntry{{Type: "<label>", Note: "[leave](day)"}},
	})
	for _, want := range []string{"&#33;&#91;badge&#93;&#40;image&#41;", "&#91;site&#93;", "&lt;label&gt;", "&#91;leave&#93;"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing literal %q", want)
		}
	}
}
