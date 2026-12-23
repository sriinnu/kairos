package browser

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kairos/internal/presets"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
)

// Accounts is everything the leave accounts page shows.
type Accounts struct {
	Date     string    `json:"date"` // today
	Accounts []Account `json:"accounts"`
	// DaySeconds and WeekSeconds are a usual day and week, to show hours as days.
	DaySeconds  int64            `json:"daySeconds"`
	WeekSeconds int64            `json:"weekSeconds"`
	Presets     []presets.Preset `json:"presets"`
	Country     string           `json:"country"` // where public holidays come from
}

// Account is one leave account. Without a balance only Taken and Planned count.
type Account struct {
	Type string `json:"type"`
	Name string `json:"name"`
	Note string `json:"note"`
	// Overtime marks the account that is the overtime balance.
	Overtime bool `json:"overtime"`
	Known    bool `json:"known"`

	BalanceSeconds int64  `json:"balanceSeconds"`
	LeftSeconds    int64  `json:"leftSeconds"`
	TakenSeconds   int64  `json:"takenSeconds"`
	PlannedSeconds int64  `json:"plannedSeconds"`
	LaterSeconds   int64  `json:"laterSeconds"`
	EarnedSeconds  *int64 `json:"earnedSeconds,omitempty"`
	LapsesSeconds  int64  `json:"lapsesSeconds"`
	YearEnd        string `json:"yearEnd"`

	// Rules is what the form starts with.
	Rules AccountRules `json:"rules"`
}

// AccountRules is an account as it is entered. Lengths are text such as 150,5 or
// 25d. Empty means that there is none.
type AccountRules struct {
	Type      string `json:"type"` // empty for a new kind of leave
	Name      string `json:"name"`
	Since     string `json:"since"`
	Left      string `json:"left"`
	Earned    string `json:"earned"`
	Yearly    string `json:"yearly"`
	Accrual   string `json:"accrual"`
	YearStart string `json:"yearStart"` // MM-DD
	CarryMax  string `json:"carryMax"`
	// AfterPlanned says that Left is already without planned leave.
	AfterPlanned bool `json:"afterPlanned"`
}

// LeaveType is a kind of leave to choose from.
type LeaveType struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// leaveTypes are the built-in types and those that the person added.
func (s *Service) leaveTypes() []LeaveType {
	var types []LeaveType
	for _, t := range work.LeaveTypes {
		types = append(types, LeaveType{ID: string(t), Name: t.Label()})
	}
	for _, a := range s.tracker.Accounts() {
		if !a.Type.BuiltIn() {
			types = append(types, LeaveType{ID: string(a.Type), Name: a.Name})
		}
	}
	return types
}

func leaveOf(e storage.LeaveEntry) Leave {
	return Leave{
		ID: e.ID, Label: e.Type.Label(), Seconds: int64(e.Minutes) * 60, BookedSeconds: int64(e.Booked) * 60,
		Kind: string(e.Type), Fixed: e.Fixed, FullDay: e.FullDay, Note: e.Note, Start: e.Start, End: e.End,
	}
}

func (s *Service) accounts(req Request) (*Accounts, error) {
	var err error
	switch req.Action {
	case "saveAccount":
		err = s.saveAccount(req.Account)
	case "removeAccount":
		err = s.tracker.RemoveAccount(work.LeaveType(req.Account.Type))
	case "addPreset":
		_, err = s.tracker.AddPreset(req.Preset, s.now())
	}
	if err != nil {
		return nil, err
	}

	states, err := s.tracker.AccountStates(s.now())
	if err != nil {
		return nil, err
	}
	result := &Accounts{
		Date: dayKey(s.now()), Accounts: []Account{}, Presets: presets.All(), Country: s.tracker.Country().Code,
		DaySeconds: int64(s.tracker.AverageDay().Seconds()), WeekSeconds: int64(s.tracker.Week().Seconds()),
	}
	for _, state := range states {
		a := Account{
			Type: string(state.Type), Name: state.Name, Note: state.Note, Known: state.Known,
			Overtime:       state.Type == work.LeaveTimeOff,
			BalanceSeconds: int64(state.Balance.Seconds()), LeftSeconds: int64(state.Left.Seconds()),
			TakenSeconds: int64(state.Taken.Seconds()), PlannedSeconds: int64(state.Planned.Seconds()),
			LaterSeconds: int64(state.Later.Seconds()), LapsesSeconds: int64(state.Lapses.Seconds()),
			Rules: rulesOf(state.Account),
		}
		if state.Earned != nil {
			earned := int64(state.Earned.Seconds())
			a.EarnedSeconds = &earned
		}
		if !state.YearEnd.IsZero() {
			a.YearEnd = dayKey(state.YearEnd)
		}
		result.Accounts = append(result.Accounts, a)
	}
	return result, nil
}

func rulesOf(a tracker.Account) AccountRules {
	rules := AccountRules{
		Type: string(a.Type), Name: a.Name, Since: a.Since, Accrual: string(a.Accrual), YearStart: a.YearStart,
	}
	if a.Since != "" {
		rules.Left = hoursText(a.Opening)
	}
	if a.Yearly > 0 {
		rules.Yearly = hoursText(a.Yearly)
	}
	if a.Earned != nil {
		rules.Earned = hoursText(*a.Earned)
	}
	if a.CarryMax != nil {
		rules.CarryMax = hoursText(*a.CarryMax)
	}
	return rules
}

// hoursText writes hours as a company list does, such as -1.235.
func hoursText(seconds int64) string {
	text := strings.TrimSuffix(strings.TrimRight(strconv.FormatFloat(float64(seconds)/3600, 'f', 3, 64), "0"), ".")
	if text == "-0" {
		return "0"
	}
	return text
}

func (s *Service) saveAccount(rules AccountRules) error {
	a := tracker.Account{
		Type: work.LeaveType(rules.Type), Name: rules.Name, Since: rules.Since,
		Accrual: tracker.Accrual(rules.Accrual), YearStart: rules.YearStart,
	}
	before := &tracker.Account{}
	if a.Type != "" {
		states, err := s.tracker.AccountStates(s.now())
		if err != nil {
			return err
		}
		for _, state := range states {
			if state.Type == a.Type {
				before = &state.Account
			}
		}
	}
	a.Note = before.Note

	// A field that wasn't changed keeps its exact value.
	read := func(field, text string, known *int64) (*int64, error) {
		if strings.TrimSpace(text) == "" {
			return nil, nil
		}
		if known != nil && hoursText(*known) == text {
			return known, nil
		}
		length, err := work.ParseHours(text, s.tracker.AverageDay(), s.tracker.Week())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", field, err)
		}
		seconds := int64(length / time.Second)
		return &seconds, nil
	}
	left, err := read("hours left", rules.Left, &before.Opening)
	if err != nil {
		return err
	}
	if left == nil {
		a.Since = ""
	} else if a.Opening = *left; a.Since == "" {
		return fmt.Errorf("choose the day on which you had these hours")
	}
	yearly, err := read("hours a year", rules.Yearly, &before.Yearly)
	if err != nil {
		return err
	}
	if yearly != nil {
		a.Yearly = *yearly
	}
	if a.Earned, err = read("earned so far", rules.Earned, before.Earned); err != nil {
		return err
	}
	if a.CarryMax, err = read("carried over at most", rules.CarryMax, before.CarryMax); err != nil {
		return err
	}
	_, err = s.tracker.SaveAccount(a, rules.AfterPlanned, s.now())
	return err
}
