package browser

import (
	"strings"
	"testing"
)

func TestSwitchProject(t *testing.T) {
	f := newFixture(t)
	f.at(0, "08:00").do(Request{Action: "start", Project: "  Acme   website "})
	status := f.at(0, "08:10").do(Request{Action: "status"})
	if status.Active.Project != "Acme website" {
		t.Fatalf("project = %q", status.Active.Project)
	}
	// Part of lunch was over at the switch; the rest comes off the next project.
	status = f.at(0, "12:10").do(Request{Action: "switchProject", ID: status.Active.ID, Project: "Beta", LunchMinutes: -1})
	if len(status.Sessions) != 2 || status.Sessions[0].LunchMinutes != 10 || status.Active.LunchMinutes != 20 ||
		status.Active.Project != "Beta" || status.TodaySeconds != hours(4) {
		t.Fatalf("after the switch: %+v, active %+v", status, status.Active)
	}
	status = f.at(0, "13:30").do(Request{Action: "switchProject", ID: status.Active.ID, Project: "ACME WEBSITE", LunchMinutes: -1})
	if status.Active.Project != "Acme website" || status.Active.LunchMinutes != 0 || status.TodaySeconds != hours(5) {
		t.Fatalf("second switch: %+v, active %+v", status, status.Active)
	}
	// A slip of less than a minute doesn't leave an entry.
	status = f.at(0, "13:30").do(Request{Action: "switchProject", ID: status.Active.ID, Project: "Gamma", LunchMinutes: -1})
	if len(status.Sessions) != 3 || status.Active.Project != "Gamma" {
		t.Fatalf("slip: %+v", status)
	}
	status = f.do(Request{Action: "switchProject", ID: status.Active.ID, Project: "Acme website", Whole: true})
	status = f.at(0, "16:30").do(Request{Action: "stop", ID: status.Active.ID, LunchMinutes: -1})
	if status.TodaySeconds != hours(8) || len(status.Projects) != 2 || status.Projects[0] != "Acme website" {
		t.Fatalf("day = %+v", status)
	}

	r := f.ask(Request{Action: "report", Unit: "week", Date: "2026-01-14"}).Report
	if len(r.Projects) != 2 || r.Projects[0].Label != "Acme website" || r.Projects[0].WorkedSeconds != hours(7) || r.Projects[0].Days != 1 ||
		!strings.Contains(r.Markdown, "| Beta         |           1 |   1:00 |          1.00 |   12% |") {
		t.Fatalf("report = %+v\n%s", r.Projects, r.Markdown)
	}
}

func TestProjectOfAnEntry(t *testing.T) {
	f := newFixture(t)
	f.at(0, "18:00").add(-1, "08:00", "12:00", 0)
	if r := f.ask(Request{Action: "report", Unit: "week", Date: "2026-01-13"}).Report; len(r.Projects) != 0 || strings.Contains(r.Markdown, "roject") {
		t.Fatalf("without projects: %+v\n%s", r.Projects, r.Markdown)
	}
	save := func(s Session) Session {
		return f.ask(Request{Action: "save", Date: "2026-01-13", Session: s}).Day.Sessions[0]
	}
	entry := f.ask(Request{Action: "day", Date: "2026-01-13"}).Day.Sessions[0]
	name := "Acme"
	entry.Project = &name
	if entry = save(entry); *entry.Project != "Acme" || entry.Change != "" {
		t.Fatalf("saved: %+v", entry)
	}
	// A page that doesn't know projects keeps them.
	entry.Project, entry.Note = nil, "Call"
	if entry = save(entry); *entry.Project != "Acme" || entry.Change == "" {
		t.Fatalf("saved without project: %+v", entry)
	}

	status := f.do(Request{Action: "renameProject", Project: "Acme", NewName: "ACME "})
	if len(status.Projects) != 1 || status.Projects[0] != "ACME" {
		t.Fatalf("renamed: %q", status.Projects)
	}
	if status = f.do(Request{Action: "renameProject", Project: "ACME"}); len(status.Projects) != 0 {
		t.Fatalf("removed: %q", status.Projects)
	}
}
