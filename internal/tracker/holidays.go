package tracker

import (
	"math"
	"time"

	"github.com/kairos/internal/holidays"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

const countryPreference = "country"

// Country is where public holidays are taken from. Both codes may be empty.
type Country struct {
	Code   string `json:"country"`
	Region string `json:"region"`
}

func (t *Tracker) loadHolidays() (err error) {
	t.country = Country{}
	if _, err := t.db.GetPreference(countryPreference, &t.country); err != nil {
		return err
	}
	t.publicHolidays = holidays.Days(t.country.Code, t.country.Region)
	t.savedHolidays, err = t.db.GetHolidays()
	return err
}

func (t *Tracker) Country() Country { return t.country }

// IsNew reports whether Kairos was never set up or used, so that it can ask for
// the country and the usual hours first.
func (t *Tracker) IsNew() (bool, error) {
	var country Country
	if chosen, err := t.db.GetPreference(countryPreference, &country); err != nil || chosen {
		return false, err
	}
	return t.db.IsEmpty()
}

// SetCountry chooses the public holidays.
func (t *Tracker) SetCountry(c Country, now time.Time) error {
	if err := holidays.Check(c.Code, c.Region); err != nil {
		return err
	}
	if err := t.db.SetPreference(countryPreference, c); err != nil {
		return err
	}
	return t.Load(now)
}

// SaveHoliday adds a holiday or changes the one on that date.
func (t *Tracker) SaveHoliday(h *storage.Holiday, now time.Time) error {
	if err := t.db.SaveHoliday(h); err != nil {
		return err
	}
	return t.Load(now)
}

// DeleteHoliday removes what was saved for a date. A public holiday of the
// country is free again then.
func (t *Tracker) DeleteHoliday(date, now time.Time) error {
	if err := t.db.DeleteHoliday(date); err != nil {
		return err
	}
	return t.Load(now)
}

// HolidayOn returns the holiday on a day, or nil. What was saved for the date
// comes before what repeats every year, and that before the country's holidays.
func (t *Tracker) HolidayOn(day time.Time) *storage.Holiday {
	date := day.Format("2006-01-02")
	var yearly *storage.Holiday
	for i := range t.savedHolidays {
		h := &t.savedHolidays[i]
		saved := h.Date.Format("2006-01-02")
		if saved == date {
			// An imported one may only be called "Public holiday".
			if name, found := t.publicHolidays[date]; found && h.Kind == work.HolidayPublic {
				h.Name = name
			}
			return h
		}
		if h.Yearly && saved < date && saved[4:] == date[4:] {
			yearly = h
		}
	}
	if yearly != nil {
		repeated := *yearly
		repeated.Date = dateOnly(day, day.Location())
		return &repeated
	}
	if name, found := t.publicHolidays[date]; found {
		return &storage.Holiday{Date: dateOnly(day, day.Location()), Name: name, Kind: work.HolidayPublic, Off: 1}
	}
	return nil
}

// freePart is the free part of a day because of a holiday, from 0 to 1.
func (t *Tracker) freePart(day time.Time) float64 {
	if h := t.HolidayOn(day); h != nil {
		return h.Off
	}
	return 0
}

// PlannedMinutes is what has to be worked on a day, without lunch.
func (t *Tracker) PlannedMinutes(day time.Time) int {
	return int(math.Round(float64(t.PlanOn(day).DayMinutes(day)) * (1 - t.freePart(day))))
}

// updateLeave gives full days of leave from a day on the hours planned for them.
// Nobody needs leave on a holiday, so there it is worth nothing, also earlier.
func (t *Tracker) updateLeave(from time.Time) error {
	first := from.Format("2006-01-02")
	return t.db.SetFullDays(func(e storage.LeaveEntry) int {
		onHoliday := t.freePart(e.Date) > 0
		planned := t.PlannedMinutes(e.Date)
		switch {
		case onHoliday || e.Minutes == 0:
			return planned
		case e.Date.Format("2006-01-02") < first || planned == 0:
			return e.Minutes
		}
		return planned
	})
}
