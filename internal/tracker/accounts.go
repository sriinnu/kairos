package tracker

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kairos/internal/presets"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

const accountsPreference = "leave_accounts"

const (
	dateFormat     = "2006-01-02"
	maxAccountName = 40
	// firstAccountYear guards against a mistyped year.
	firstAccountYear = 2000
)

// Accrual is when new leave is added to an account.
type Accrual string

const (
	AccrualNone    Accrual = ""        // only what is entered
	AccrualYearly  Accrual = "yearly"  // everything when the leave year starts
	AccrualMonthly Accrual = "monthly" // a twelfth on the first of every month
)

// Account is one kind of leave with its balance and rules. Every rule is the
// person's own; a country only suggests values.
//
// The account for time off is the overtime balance, so its start is kept there
// and the rules stay empty.
type Account struct {
	Type work.LeaveType `json:"type"`
	Name string         `json:"name"`
	// Since is the day on whose morning Opening was the balance, before anything
	// planned from then on. It is empty until a balance is entered.
	Since   string `json:"since"`
	Opening int64  `json:"openingSeconds"`
	// Earned is the part of the leave earned so far on Since, for companies that
	// show it next to the balance of the whole year.
	Earned    *int64  `json:"earnedSeconds,omitempty"`
	Yearly    int64   `json:"yearlySeconds"`
	Accrual   Accrual `json:"accrual"`
	YearStart string  `json:"yearStart"` // MM-DD
	// CarryMax is what may be taken into a new leave year at most. Missing means
	// everything, and 0 that unused leave is lost.
	CarryMax *int64 `json:"carryMaxSeconds,omitempty"`
	Note     string `json:"note,omitempty"`
	// Removed accounts are only kept for the name of entries that are still there.
	Removed bool `json:"removed,omitempty"`
}

// AccountState is an account on a day.
type AccountState struct {
	Account
	// Known is false until there is a balance to count from. Balance and Left mean
	// nothing then.
	Known   bool
	Balance time.Duration // until yesterday
	Taken   time.Duration // in this leave year, until yesterday
	Planned time.Duration // from today until the leave year ends
	Later   time.Duration // planned after that
	Left    time.Duration // Balance minus Planned
	Earned  *time.Duration
	// YearEnd is the last day of the leave year. It is zero without one.
	YearEnd time.Time
	Lapses  time.Duration // the part of Left that can't be carried over
}

func (t *Tracker) loadAccounts() error {
	t.accounts = nil
	if _, err := t.db.GetPreference(accountsPreference, &t.accounts); err != nil {
		return err
	}
	names := make(map[work.LeaveType]string)
	for _, a := range t.accounts {
		names[a.Type] = a.Name
	}
	work.SetLeaveNames(names)
	return nil
}

func (t *Tracker) saveAccounts(accounts []Account) error {
	if err := t.db.SetPreference(accountsPreference, accounts); err != nil {
		return err
	}
	return t.loadAccounts()
}

// Accounts returns the accounts in the order in which they were added.
func (t *Tracker) Accounts() []Account {
	var accounts []Account
	for _, a := range t.accounts {
		if !a.Removed {
			accounts = append(accounts, a)
		}
	}
	return accounts
}

// Account returns the account of a type, or nil.
func (t *Tracker) Account(leaveType work.LeaveType) *Account {
	for _, a := range t.accounts {
		if a.Type == leaveType && !a.Removed {
			return &a
		}
	}
	return nil
}

// AverageDay is the length of a usual work day, to show hours as days.
func (t *Tracker) AverageDay() time.Duration {
	days := 0
	for _, day := range t.schedule.Days {
		if day.Hours > 0 {
			days++
		}
	}
	if days == 0 {
		return 0
	}
	return time.Duration(t.schedule.WeeklyHours() * float64(time.Hour) / float64(days)).Round(time.Second)
}

// Week is the length of a usual week.
func (t *Tracker) Week() time.Duration {
	return time.Duration(t.schedule.WeeklyHours() * float64(time.Hour)).Round(time.Second)
}

// SaveAccount adds an account, or changes the one of its type. An empty type
// makes a new one from the name. With afterPlanned, Opening was already without
// the leave that is planned, so what Kairos knows of is added back.
func (t *Tracker) SaveAccount(a Account, afterPlanned bool, now time.Time) (*Account, error) {
	if err := t.checkAccount(&a, now); err != nil {
		return nil, err
	}
	if a.Since != "" && afterPlanned {
		entries, err := t.leaveSince(a)
		if err != nil {
			return nil, err
		}
		end := leaveYearEnd(a, dateOnly(now, t.db.Location()))
		for _, e := range entries {
			if end.IsZero() || !e.Date.After(end) {
				a.Opening += int64(e.Minutes) * 60
			}
		}
	}
	if a.Type == work.LeaveTimeOff {
		if a.Since != "" {
			since, _ := t.parseDay(a.Since)
			if err := t.SetBalance(since, time.Duration(a.Opening)*time.Second, now); err != nil {
				return nil, err
			}
		}
		a = Account{Type: a.Type, Name: a.Name, Note: a.Note}
	}
	accounts := slices.Clone(t.accounts)
	i := slices.IndexFunc(accounts, func(other Account) bool { return other.Type == a.Type })
	if i < 0 {
		accounts = append(accounts, a)
	} else {
		accounts[i] = a
	}
	return &a, t.saveAccounts(accounts)
}

func (t *Tracker) checkAccount(a *Account, now time.Time) error {
	a.Name = strings.Join(strings.Fields(a.Name), " ")
	a.Removed = false
	if a.Name == "" && a.Type != "" {
		a.Name = a.Type.Label()
	}
	if len([]rune(a.Name)) > maxAccountName {
		return fmt.Errorf("the name can have at most %d characters", maxAccountName)
	}
	if known, err := work.ParseLeaveType(a.Name); err == nil && known != a.Type {
		// The name of a removed account is free again, together with its entries.
		if a.Type != "" || t.Account(known) != nil || known.BuiltIn() {
			return fmt.Errorf("there already is leave called %s", known.Label())
		}
		a.Type = known
	}
	if a.Type == "" {
		a.Type = work.NewLeaveType(a.Name)
		if a.Type == work.NewLeaveType("") {
			return fmt.Errorf("the account needs a name")
		}
	}
	return a.checkRules(t.db.Location(), now)
}

func (a *Account) checkRules(loc *time.Location, now time.Time) error {
	if strings.IndexFunc(a.Name, work.IsDisplayControl) >= 0 {
		return fmt.Errorf("leave names can't contain control characters")
	}
	if !a.Type.Valid() {
		return fmt.Errorf("there is no leave of the type %q", a.Type)
	}

	limit := int64(maxOpening / time.Second)
	amounts := []int64{a.Opening, a.Yearly}
	for _, optional := range []*int64{a.Earned, a.CarryMax} {
		if optional != nil {
			amounts = append(amounts, *optional)
		}
	}
	for _, amount := range amounts {
		if amount > limit || amount < -limit {
			return fmt.Errorf("an account can't have more than %d hours", limit/3600)
		}
	}
	if a.Yearly < 0 || (a.CarryMax != nil && *a.CarryMax < 0) {
		return fmt.Errorf("the hours per year and the limit can't be negative")
	}

	if a.Since == "" {
		a.Opening, a.Earned = 0, nil
	} else {
		since, err := time.ParseInLocation(dateFormat, a.Since, loc)
		if err != nil {
			return fmt.Errorf("%q is not a date like 2026-12-31", a.Since)
		}
		if !now.IsZero() && since.After(now) {
			return fmt.Errorf("the balance can't start in the future")
		}
		if since.Year() < firstAccountYear {
			return fmt.Errorf("the balance can't start before %d", firstAccountYear)
		}
	}

	switch a.Accrual {
	case AccrualNone:
		a.Yearly = 0
	case AccrualYearly, AccrualMonthly:
		if a.Yearly == 0 {
			a.Accrual = AccrualNone
		}
	default:
		return fmt.Errorf("new leave comes yearly, monthly or not at all")
	}
	if a.Accrual == AccrualNone {
		a.YearStart, a.CarryMax = "", nil
		return nil
	}
	if a.YearStart == "" {
		a.YearStart = "01-01"
	}
	// 2001 has no 29 February, so the day exists in every year.
	if _, err := time.Parse(dateFormat, "2001-"+a.YearStart); err != nil {
		return fmt.Errorf("%q is not a day of every year, such as 01-01 for 1 January", a.YearStart)
	}
	if a.Accrual == AccrualMonthly {
		a.Earned = nil // the balance itself is what has been earned
	}
	return nil
}

func (t *Tracker) parseDay(s string) (time.Time, error) {
	day, err := time.ParseInLocation(dateFormat, s, t.db.Location())
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date like 2026-12-31", s)
	}
	return day, nil
}

// RemoveAccount forgets an account and its rules. Leave that was recorded stays.
func (t *Tracker) RemoveAccount(leaveType work.LeaveType) error {
	a := t.Account(leaveType)
	if a == nil {
		return fmt.Errorf("there is no such account")
	}
	count, err := t.db.CountLeave(leaveType)
	if err != nil {
		return err
	}
	accounts := slices.DeleteFunc(slices.Clone(t.accounts), func(other Account) bool { return other.Type == leaveType })
	if count > 0 && !leaveType.BuiltIn() {
		accounts = append(accounts, Account{Type: leaveType, Name: a.Name, Removed: true})
	}
	return t.saveAccounts(accounts)
}

// AddPreset adds the accounts that are usual in a country. Accounts that exist
// stay as they are, and so does the overtime balance.
func (t *Tracker) AddPreset(code string, now time.Time) (added []Account, err error) {
	preset, err := presets.For(code)
	if err != nil {
		return nil, err
	}
	for _, p := range preset.Accounts {
		leaveType := p.Type
		if leaveType == "" {
			leaveType = work.NewLeaveType(p.Name)
		}
		if t.Account(leaveType) != nil {
			continue
		}
		// The type stays empty for a new kind, so that a removed one is found again.
		a := Account{
			Type: p.Type, Name: p.Name, Accrual: Accrual(p.Accrual), YearStart: p.YearStart, Note: p.Note,
			Yearly: t.presetSeconds(p.Weeks, p.Days),
		}
		if p.CarryDays != nil {
			carry := t.presetSeconds(0, *p.CarryDays)
			a.CarryMax = &carry
		}
		saved, err := t.SaveAccount(a, false, now)
		if err != nil {
			return added, err
		}
		added = append(added, *saved)
	}
	return added, nil
}

func (t *Tracker) presetSeconds(weeks, days float64) int64 {
	length := weeks*float64(t.Week()) + days*float64(t.AverageDay())
	return int64(time.Duration(length).Round(time.Minute) / time.Second)
}

// AccountStates works out every account.
func (t *Tracker) AccountStates(now time.Time) ([]AccountState, error) {
	var states []AccountState
	for _, a := range t.Accounts() {
		state, err := t.accountState(a, now)
		if err != nil {
			return nil, err
		}
		states = append(states, *state)
	}
	return states, nil
}

func (t *Tracker) accountState(a Account, now time.Time) (*AccountState, error) {
	today := dateOnly(now, t.db.Location())
	if a.Type == work.LeaveTimeOff {
		return t.timeOffState(a, today)
	}
	s := &AccountState{Account: a, YearEnd: leaveYearEnd(a, today)}

	// Without a leave year, the calendar year is what was taken this year.
	yearStart := time.Date(today.Year(), 1, 1, 0, 0, 0, 0, today.Location())
	if !s.YearEnd.IsZero() {
		yearStart = s.YearEnd.AddDate(-1, 0, 1)
	}
	entries, err := t.leaveOf(a.Type, yearStart)
	if err != nil {
		return nil, err
	}
	s.addPlanned(entries, today)
	for _, e := range entries {
		if e.Date.Before(today) {
			s.Taken += e.length()
		}
	}
	if a.Since == "" {
		return s, nil
	}

	since, err := t.parseDay(a.Since)
	if err != nil {
		return nil, err
	}
	if entries, err = t.leaveSince(a); err != nil {
		return nil, err
	}
	taken := make(map[string]time.Duration)
	for _, e := range entries {
		taken[e.Date.Format(dateFormat)] += e.length()
	}

	balance := time.Duration(a.Opening) * time.Second
	var earned time.Duration
	if a.Earned != nil {
		earned = time.Duration(*a.Earned) * time.Second
	}
	yearly := time.Duration(a.Yearly) * time.Second
	for day := since; !day.After(today); day = day.AddDate(0, 0, 1) {
		if day.After(since) {
			// What was there on since already includes that day's new leave.
			if a.startsYear(day) && a.CarryMax != nil {
				if lost := balance - time.Duration(*a.CarryMax)*time.Second; lost > 0 {
					balance -= lost
					earned = min(earned, balance)
				}
			}
			balance += a.grant(day)
		}
		if day.Before(today) {
			balance -= taken[day.Format(dateFormat)]
			earned += yearly/time.Duration(daysInLeaveYear(a, day)) - taken[day.Format(dateFormat)]
		}
	}
	s.Known, s.Balance = true, balance
	s.Left = balance - s.Planned
	if a.Earned != nil {
		s.Earned = &earned
	}
	if a.CarryMax != nil {
		s.Lapses = max(0, s.Left-time.Duration(*a.CarryMax)*time.Second)
	}
	return s, nil
}

// timeOffState shows the overtime balance as an account, so there is only one
// number for it.
func (t *Tracker) timeOffState(a Account, today time.Time) (*AccountState, error) {
	b, err := t.Balance(today)
	if err != nil {
		return nil, err
	}
	a.Since, a.Opening = b.Since.Format(dateFormat), int64(b.Opening/time.Second)
	s := &AccountState{Account: a, Known: true, Balance: b.Total}
	entries, err := t.leaveOf(a.Type, time.Date(today.Year(), 1, 1, 0, 0, 0, 0, today.Location()))
	if err != nil {
		return nil, err
	}
	s.addPlanned(entries, today)
	for _, e := range entries {
		if e.Date.Before(today) {
			s.Taken += e.length()
		}
	}
	s.Left = s.Balance - s.Planned
	return s, nil
}

func (s *AccountState) addPlanned(entries []accountEntry, today time.Time) {
	for _, e := range entries {
		switch {
		case e.Date.Before(today):
		case s.YearEnd.IsZero() || !e.Date.After(s.YearEnd):
			s.Planned += e.length()
		default:
			s.Later += e.length()
		}
	}
}

type accountEntry struct{ storage.LeaveEntry }

func (e accountEntry) length() time.Duration { return time.Duration(e.Minutes) * time.Minute }

// leaveOf returns the leave of one type from a day on, however far ahead.
func (t *Tracker) leaveOf(leaveType work.LeaveType, from time.Time) ([]accountEntry, error) {
	all, err := t.db.GetLeaveInRange(from, time.Date(9999, 1, 1, 0, 0, 0, 0, from.Location()))
	if err != nil {
		return nil, err
	}
	var entries []accountEntry
	for _, e := range all {
		if e.Type == leaveType {
			entries = append(entries, accountEntry{e})
		}
	}
	return entries, nil
}

func (t *Tracker) leaveSince(a Account) ([]accountEntry, error) {
	since, err := t.parseDay(a.Since)
	if err != nil {
		return nil, err
	}
	return t.leaveOf(a.Type, since)
}

func (a Account) startsYear(day time.Time) bool {
	return a.Accrual != AccrualNone && day.Format("01-02") == a.YearStart
}

// grant is the new leave on a day.
func (a Account) grant(day time.Time) time.Duration {
	yearly := time.Duration(a.Yearly) * time.Second
	switch {
	case a.Accrual == AccrualYearly && a.startsYear(day):
		return yearly
	case a.Accrual == AccrualMonthly && day.Day() == 1:
		return yearly / 12
	}
	return 0
}

// leaveYearEnd is the last day of the leave year that day is in, or zero if the
// account has no leave year.
func leaveYearEnd(a Account, day time.Time) time.Time {
	if a.Accrual == AccrualNone {
		return time.Time{}
	}
	start, err := time.Parse(dateFormat, "2001-"+a.YearStart)
	if err != nil {
		return time.Time{}
	}
	next := time.Date(day.Year(), start.Month(), start.Day(), 0, 0, 0, 0, day.Location())
	if !next.After(day) {
		next = next.AddDate(1, 0, 0)
	}
	return next.AddDate(0, 0, -1)
}

func daysInLeaveYear(a Account, day time.Time) int {
	end := leaveYearEnd(a, day)
	if end.IsZero() {
		return 365
	}
	next := end.AddDate(0, 0, 1)
	first := next.AddDate(-1, 0, 0)
	utc := func(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC) }
	return int(utc(next).Sub(utc(first)).Hours() / 24)
}
