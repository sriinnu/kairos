package tracker

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/presets"
	"github.com/kairos/internal/work"
)

func seconds(hours float64) int64 { return int64(math.Round(hours * 3600)) }

func ptr[T any](v T) *T { return &v }

func save(t *testing.T, tr *Tracker, a Account, afterPlanned bool) *Account {
	t.Helper()
	saved, err := tr.SaveAccount(a, afterPlanned, tr.now())
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func state(t *testing.T, tr *Tracker, kind work.LeaveType) AccountState {
	t.Helper()
	states, err := tr.AccountStates(tr.now())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range states {
		if s.Type == kind {
			return s
		}
	}
	t.Fatalf("no account %s in %+v", kind, states)
	return AccountState{}
}

func wantLength(t *testing.T, name string, got time.Duration, want float64) {
	t.Helper()
	if d := got - time.Duration(seconds(want))*time.Second; d.Abs() > time.Second {
		t.Errorf("%s = %.4fh, want %.4fh", name, got.Hours(), want)
	}
}

// Like the list a company shows: the total is after what is planned.
func TestCompanyBalances(t *testing.T) {
	tr, db, day := newWorkTracker(t)
	addLeave(t, tr, work.LeaveVacation, day(4), 0)
	save(t, tr, Account{
		Type: work.LeaveVacation, Since: "2027-02-03", Opening: seconds(150.5), Earned: ptr(seconds(20.05)),
		Yearly: seconds(192.5), Accrual: AccrualYearly,
	}, true)
	s := state(t, tr, work.LeaveVacation)
	wantLength(t, "left", s.Left, 150.5)
	wantLength(t, "planned", s.Planned, 8.25)
	wantLength(t, "balance", s.Balance, 158.75)
	wantLength(t, "earned", *s.Earned, 20.05)
	if got := s.YearEnd.Format(dateFormat); got != "2027-12-31" {
		t.Errorf("the leave year ends on %s", got)
	}

	// More vacation lowers what is left; leave of the next year doesn't yet.
	addLeave(t, tr, work.LeaveVacation, day(5), 0)
	if _, err := tr.AddLeave(work.LeaveVacation, day(1).AddDate(1, 0, 0), day(1).AddDate(1, 0, 0), 0, ""); err != nil {
		t.Fatal(err)
	}
	s = state(t, tr, work.LeaveVacation)
	wantLength(t, "left", s.Left, 145)
	wantLength(t, "later", s.Later, 8.25)

	// Work on the day of leave gives the hours back.
	workOn(t, db, day(4), hoursOf(3))
	wantLength(t, "left after working", state(t, tr, work.LeaveVacation).Left, 148)

	free := save(t, tr, Account{Name: "Freizeitoption", Since: "2027-02-03"}, false)
	if free.Type != "leave-freizeitoption" {
		t.Fatalf("type = %s", free.Type)
	}
	addLeave(t, tr, free.Type, day(8), 2)
	wantLength(t, "Freizeitoption", state(t, tr, free.Type).Left, -2)
}

func TestTimeOffAccountIsTheOvertimeBalance(t *testing.T) {
	tr, db, day := newWorkTracker(t)
	save(t, tr, Account{Type: work.LeaveTimeOff, Name: "Zeitausgleich", Since: "2027-02-02", Opening: seconds(-1.235)}, false)
	workOn(t, db, day(2), hoursOf(9.25))
	addLeave(t, tr, work.LeaveTimeOff, day(5), 0)
	b, err := tr.Balance(tr.now())
	if err != nil {
		t.Fatal(err)
	}
	s := state(t, tr, work.LeaveTimeOff)
	if s.Balance != b.Total {
		t.Errorf("account %s, overtime %s", s.Balance, b.Total)
	}
	wantLength(t, "balance", s.Balance, -0.235)
	wantLength(t, "left", s.Left, -0.235-5.5)
	if work.LeaveTimeOff.Label() != "Zeitausgleich" {
		t.Errorf("label = %s", work.LeaveTimeOff.Label())
	}
	// Changing only the name keeps the balance.
	save(t, tr, Account{Type: work.LeaveTimeOff, Name: "Comp time"}, false)
	wantLength(t, "balance after renaming", state(t, tr, work.LeaveTimeOff).Balance, -0.235)
}

func TestNewLeaveYears(t *testing.T) {
	tests := []struct {
		name    string
		account Account
		balance float64
	}{
		{"none", Account{Since: "2024-06-01", Opening: seconds(10)}, 10},
		{"yearly", Account{Since: "2024-06-01", Opening: seconds(10), Accrual: AccrualYearly, Yearly: seconds(100)}, 310},
		{"starting on the first day", Account{Since: "2027-01-01", Opening: seconds(10), Accrual: AccrualYearly, Yearly: seconds(100)}, 10},
		{"limited", Account{Since: "2024-06-01", Opening: seconds(90), Accrual: AccrualYearly, Yearly: seconds(100), CarryMax: ptr(seconds(20))}, 120},
		{"lost", Account{Since: "2026-06-01", Opening: seconds(90), Accrual: AccrualYearly, Yearly: seconds(100), CarryMax: ptr(int64(0))}, 100},
		{"debt stays", Account{Since: "2026-06-01", Opening: seconds(-5), Accrual: AccrualYearly, Yearly: seconds(100), CarryMax: ptr(int64(0))}, 95},
		{"own year", Account{Since: "2026-01-01", Opening: 0, Accrual: AccrualYearly, Yearly: seconds(100), YearStart: "04-01"}, 100},
		{"monthly", Account{Since: "2026-12-15", Opening: seconds(1), Accrual: AccrualMonthly, Yearly: seconds(120)}, 21},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tr, _, _ := newWorkTracker(t)
			test.account.Type = work.LeaveVacation
			save(t, tr, test.account, false)
			wantLength(t, "balance", state(t, tr, work.LeaveVacation).Balance, test.balance)
		})
	}
}

func TestEarnedSoFar(t *testing.T) {
	tr, _, day := newWorkTracker(t)
	save(t, tr, Account{Type: work.LeaveVacation, Since: "2027-01-04", Opening: seconds(200), Earned: ptr(seconds(5)), Accrual: AccrualYearly, Yearly: seconds(365)}, false)
	addLeave(t, tr, work.LeaveVacation, day(2), 0)
	s := state(t, tr, work.LeaveVacation)
	wantLength(t, "earned", *s.Earned, 5+30-8.25)
	wantLength(t, "taken", s.Taken, 8.25)
}

func TestAccountWithoutBalance(t *testing.T) {
	tr, _, day := newWorkTracker(t)
	save(t, tr, Account{Type: work.LeaveVacation, Accrual: AccrualYearly, Yearly: seconds(192.5)}, true)
	addLeave(t, tr, work.LeaveVacation, day(2), 0)
	addLeave(t, tr, work.LeaveVacation, day(5), 0)
	s := state(t, tr, work.LeaveVacation)
	if s.Known {
		t.Error("the balance is known")
	}
	wantLength(t, "taken", s.Taken, 8.25)
	wantLength(t, "planned", s.Planned, 5.5)
}

func TestAccountsThatCannotBeRight(t *testing.T) {
	tr, _, _ := newWorkTracker(t)
	save(t, tr, Account{Name: "Casual leave"}, false)
	for want, a := range map[string]Account{
		"in the future":      {Type: work.LeaveVacation, Since: "2027-02-04"},
		"needs a name":       {Name: " ! "},
		"already is leave":   {Name: "casual-leave"},
		"called Vacation":    {Name: "vacation"},
		"not a day":          {Type: work.LeaveVacation, Accrual: AccrualYearly, Yearly: 3600, YearStart: "02-29"},
		"more than":          {Type: work.LeaveVacation, Since: "2027-02-01", Opening: seconds(9999)},
		"can't be negative":  {Type: work.LeaveVacation, Accrual: AccrualYearly, Yearly: -1},
		"no leave of":        {Type: "own"},
		"yearly, monthly or": {Type: work.LeaveVacation, Accrual: "weekly"},
	} {
		if _, err := tr.SaveAccount(a, false, tr.now()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: error %v, want %q", a, err, want)
		}
	}
}

func TestRemovedAccountKeepsItsName(t *testing.T) {
	tr, _, day := newWorkTracker(t)
	a := save(t, tr, Account{Name: "Casual leave"}, false)
	addLeave(t, tr, a.Type, day(4), 0)
	if err := tr.RemoveAccount(a.Type); err != nil {
		t.Fatal(err)
	}
	if len(tr.Accounts()) != 0 || a.Type.Label() != "Casual leave" {
		t.Fatalf("accounts %+v, label %q", tr.Accounts(), a.Type.Label())
	}
	if again := save(t, tr, Account{Name: "casual leave"}, false); again.Type != a.Type || len(tr.Accounts()) != 1 {
		t.Fatalf("again: %+v, %+v", again, tr.Accounts())
	}
}

func TestPresets(t *testing.T) {
	for _, p := range presets.All() {
		tr, _, _ := newWorkTracker(t)
		save(t, tr, Account{Type: work.LeaveVacation, Name: "Mine", Since: "2027-02-01", Opening: seconds(7)}, false)
		if _, err := tr.AddPreset(p.Country, tr.now()); err != nil {
			t.Errorf("%s: %v", p.Country, err)
		}
		if a := tr.Account(work.LeaveVacation); a.Name != "Mine" || a.Opening != seconds(7) {
			t.Errorf("%s changed an account: %+v", p.Country, a)
		}
		if len(tr.Accounts()) != len(p.Accounts) || len(p.Sources) == 0 || p.Summary == "" {
			t.Errorf("%s: %d accounts, preset %+v", p.Country, len(tr.Accounts()), p)
		}
	}
	tr, _, _ := newWorkTracker(t)
	if _, err := tr.AddPreset("at", tr.now()); err != nil {
		t.Fatal(err)
	}
	if a := tr.Account(work.LeaveVacation); a.Yearly != seconds(192.5) {
		t.Errorf("Austria gives %.2f hours", float64(a.Yearly)/3600)
	}
	if _, err := tr.AddPreset("XX", tr.now()); err == nil {
		t.Error("XX has a preset")
	}
}
