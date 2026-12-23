package browser

import (
	"strings"
	"testing"
)

func (f *fixture) account(kind string) Account {
	f.t.Helper()
	for _, a := range f.ask(Request{Action: "accounts"}).Accounts.Accounts {
		if a.Type == kind {
			return a
		}
	}
	f.t.Fatalf("there is no account %s", kind)
	return Account{}
}

func TestLeaveAccounts(t *testing.T) {
	f := newFixture(t)
	f.at(0, "09:00").load()
	if a := f.ask(Request{Action: "accounts"}).Accounts; len(a.Accounts) != 0 || len(a.Presets) != 14 || a.DaySeconds != hours(7.7) {
		t.Fatalf("at first: %+v", a)
	}
	f.ask(Request{Action: "addPreset", Preset: "AT"})
	if a := f.account("vacation"); a.Known || a.Rules.Yearly != "192.5" {
		t.Fatalf("preset: %+v", a)
	}

	// Tomorrow is planned, and the company has taken it off already.
	f.ask(Request{Action: "addLeave", Date: "2026-01-15", Leave: NewLeave{Type: "vacation", Until: "2026-01-15"}})
	rules := AccountRules{
		Type: "vacation", Name: "Urlaub", Since: "2026-01-14", Left: "150,5", Earned: "20,05", Yearly: "25d",
		Accrual: "yearly", YearStart: "01-01", AfterPlanned: true,
	}
	f.ask(Request{Action: "saveAccount", Account: rules})
	a := f.account("vacation")
	if a.LeftSeconds != 541800 || a.PlannedSeconds != hours(7.7) || *a.EarnedSeconds != 72180 || a.YearEnd != "2026-12-31" || a.Note == "" {
		t.Fatalf("vacation: %+v", a)
	}
	// Saving the form again as it was filled in changes nothing.
	f.ask(Request{Action: "saveAccount", Account: a.Rules})
	if again := f.account("vacation"); again.LeftSeconds != a.LeftSeconds || again.Rules != a.Rules {
		t.Fatalf("saved again: %+v", again)
	}

	f.ask(Request{Action: "saveAccount", Account: AccountRules{Type: "time_off", Name: "Zeitausgleich", Since: "2026-01-14", Left: "-1,235"}})
	status := f.do(Request{Action: "status"})
	if a := f.account("time_off"); a.LeftSeconds != -4446 || status.Balance.Seconds != -4446 || a.Rules.Left != "-1.235" {
		t.Fatalf("time in lieu: %+v, overtime %+v", a, status.Balance)
	}

	// The added kind can be booked like the others, by its id.
	added := status.LeaveTypes[len(status.LeaveTypes)-1]
	if added != (LeaveType{"leave-freizeitoption", "Freizeitoption"}) || len(status.LeaveTypes) != 4 {
		t.Fatalf("types: %+v", status.LeaveTypes)
	}
	f.ask(Request{Action: "addLeave", Date: "2026-01-16", Leave: NewLeave{Type: added.ID, Until: "2026-01-16", Hours: 2}})
	report := f.ask(Request{Action: "report", Unit: "week", Date: "2026-01-16"}).Report
	if len(report.Leave) != 2 || report.Leave[1].Label != "Freizeitoption" || !strings.Contains(report.Markdown, "Freizeitoption") {
		t.Fatalf("report: %+v", report.Leave)
	}

	f.fails(Request{Action: "saveAccount", Account: AccountRules{Name: "X", Left: "5"}}, "choose the day")
	f.fails(Request{Action: "saveAccount", Account: AccountRules{Name: "X", Left: "five", Since: "2026-01-14"}}, "not a number of hours")
	f.fails(Request{Action: "addPreset", Preset: "ZZ"}, "no starting point")
	f.ask(Request{Action: "removeAccount", Account: AccountRules{Type: added.ID}})
	if got := len(f.do(Request{Action: "status"}).LeaveTypes); got != 3 {
		t.Fatalf("%d types after removing one", got)
	}
}

func TestStatusOnAWorkedLeaveDay(t *testing.T) {
	f := newFixture(t)
	f.at(0, "13:00").load()
	f.ask(Request{Action: "addLeave", Date: "2026-01-14", Leave: NewLeave{Type: "vacation", Until: "2026-01-14"}})
	if s := f.do(Request{Action: "status"}); !s.OnLeave || s.TargetSeconds != 0 {
		t.Fatalf("before work: %+v", s)
	}
	f.add(0, "08:00", "11:00", 0)
	s := f.do(Request{Action: "status"})
	if s.OnLeave || s.TargetSeconds != hours(3) || s.TodaySeconds != hours(3) || s.GoalSeconds != 121680 {
		t.Fatalf("after three hours: %+v", s)
	}
	if l := s.Leave[0]; l.Seconds != hours(4.7) || l.BookedSeconds != hours(7.7) || l.FullDay {
		t.Fatalf("leave: %+v", l)
	}
	if b := f.at(1, "09:00").do(Request{Action: "status"}).Balance.Seconds; b != 0 {
		t.Fatalf("balance = %d", b)
	}
}
