package browser

import (
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
)

func TestWeekFromSunday(t *testing.T) {
	t.Cleanup(func() { work.SetFirstDay(time.Monday) })
	f := newFixture(t)
	f.at(0, "18:00").load()
	if !f.do(Request{Action: "status"}).IsNew {
		t.Fatal("an empty Kairos isn't new")
	}
	f.add(-3, "08:00", "10:00", 0) // Sunday, 11 January 2026
	f.add(-2, "08:00", "11:00", 0)
	if week := f.do(Request{Action: "status"}).WeekSeconds; week != hours(3) {
		t.Fatalf("week from Monday = %d", week)
	}
	status := f.do(Request{Action: "saveFormat", Format: &tracker.Format{FirstDay: time.Sunday, Hours12: true}})
	if status.WeekSeconds != hours(5) || status.Week[0].Date != "2026-01-11" || status.SettingsFrom != "2026-01-11" || !status.Format.Hours12 || status.IsNew {
		t.Fatalf("week from Sunday = %+v", status)
	}
	r := f.ask(Request{Action: "report", Unit: "week", Date: "2026-01-17"}).Report
	if r.Label != "11 to 17 Jan 2026" || r.FileName != "kairos-2026-week-03.md" || r.Total.WorkedSeconds != hours(5) || r.Next != "2026-01-18" ||
		!strings.Contains(r.Markdown, "Week 3 (11 to 17 Jan 2026)") {
		t.Fatalf("report = %+v", r)
	}
}
