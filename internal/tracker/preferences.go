package tracker

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/kairos/internal/holidays"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// CheckPreferences validates transferred settings without changing the
// current week, holiday calendar or leave names. Keep unknown settings for
// newer versions. The transfer reader limits their size too.
func CheckPreferences(s *storage.Snapshot) error {
	types := make(map[work.LeaveType]bool)
	for _, id := range work.LeaveTypes {
		types[id] = true
	}
	for name, value := range s.Preferences {
		if err := checkPreference(name, value, types); err != nil {
			return fmt.Errorf("invalid %q preference: %w", name, err)
		}
	}
	for _, row := range s.Leave {
		if !types[work.LeaveType(row.Type)] {
			return fmt.Errorf("leave on %s has an unknown type", row.Date)
		}
	}
	return nil
}

func checkPreference(name string, value json.RawMessage, types map[work.LeaveType]bool) error {
	switch name {
	case formatPreference:
		var f *Format
		if json.Unmarshal(value, &f) != nil || f == nil {
			return errors.New("expected week and time settings")
		}
		return work.CheckFirstDay(f.FirstDay)
	case countryPreference:
		var c *Country
		if json.Unmarshal(value, &c) != nil || c == nil {
			return errors.New("expected holiday settings")
		}
		return holidays.Check(c.Code, c.Region)
	case limitsPreference:
		var c *LimitChoice
		if json.Unmarshal(value, &c) != nil || c == nil {
			return errors.New("expected work limits")
		}
		return c.check()
	case accountsPreference:
		var accounts []Account
		if err := json.Unmarshal(value, &accounts); err != nil {
			return err
		}
		// A transfer can cross time zones. Check saved dates without imposing
		// today's date on the receiving computer.
		for _, a := range accounts {
			if len([]rune(a.Name)) > maxAccountName {
				return errors.New("leave account name is too long")
			}
			if err := a.checkRules(time.UTC, time.Time{}); err != nil {
				return err
			}
			// Removed accounts still name historical leave.
			types[a.Type] = true
		}
	case balancePreference:
		// Older files omit the date, which defaults to the current week's start.
		b := &balanceStart{Since: dateFormat}
		if json.Unmarshal(value, &b) != nil || b == nil {
			return errors.New("expected an opening balance")
		}
		if _, err := time.Parse(dateFormat, b.Since); err != nil {
			return err
		}
		const minutes = int(maxOpening / time.Minute)
		const seconds = int64(maxOpening / time.Second)
		if b.Minutes < -minutes || b.Minutes > minutes || (b.Seconds != nil && (*b.Seconds < -seconds || *b.Seconds > seconds)) {
			return errors.New("opening balance is out of range")
		}
	}
	return nil
}
