package browser

import (
	"fmt"
	"strings"
	"time"

	"github.com/kairos/internal/holidays"
	"github.com/kairos/internal/report"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
)

// Holiday is a public holiday or one of the person's own.
type Holiday struct {
	Date string           `json:"date"`
	Name string           `json:"name"`
	Kind work.HolidayKind `json:"kind"`
	// Off is the free part of the day: 1, 0.5, or 0 for a holiday that is worked.
	Off    float64 `json:"off"`
	Yearly bool    `json:"yearly"`
}

// Holidays is a year's holidays, with everything that can be chosen.
type Holidays struct {
	tracker.Country
	Year      int                `json:"year"`
	Days      []Holiday          `json:"days"`
	Countries []holidays.Country `json:"countries"`
	// Festivals suggests names for own holidays, with their next date, or the closest one if
	// the request was for a day in the past.
	Festivals map[string]string `json:"festivals"`
}

func holidayOf(h *storage.Holiday) *Holiday {
	if h == nil {
		return nil
	}
	return &Holiday{Date: dayKey(h.Date), Name: h.Name, Kind: h.Kind, Off: h.Off, Yearly: h.Yearly}
}

// Holidays lists the holidays of the year that date is in.
func (s *Service) Holidays(date string) (*Holidays, error) {
	day, err := s.parseDate(date)
	if err != nil {
		return nil, err
	}
	first := time.Date(day.Year(), 1, 1, 0, 0, 0, 0, day.Location())
	result := &Holidays{
		Country: s.tracker.Country(), Year: day.Year(), Days: []Holiday{},
		Countries: holidays.Countries(), Festivals: holidays.Festivals(day, dayKey(day) < dayKey(s.now())),
	}
	for _, h := range s.holidaysIn(first, first.AddDate(1, 0, -1)) {
		result.Days = append(result.Days, *holidayOf(&h))
	}
	return result, nil
}

func (s *Service) holidaysIn(from, to time.Time) []storage.Holiday {
	var result []storage.Holiday
	for day := report.StartOfDay(from); !day.After(to); day = day.AddDate(0, 0, 1) {
		if h := s.tracker.HolidayOn(day); h != nil {
			result = append(result, *h)
		}
	}
	return result
}

// SaveHoliday adds a holiday or changes the one on its date.
func (s *Service) SaveHoliday(h *Holiday) error {
	if h == nil {
		return fmt.Errorf("there is no holiday to save")
	}
	date, err := s.parseDate(h.Date)
	if err != nil {
		return err
	}
	return s.tracker.SaveHoliday(&storage.Holiday{
		Date: date, Name: strings.TrimSpace(h.Name), Kind: h.Kind, Off: h.Off, Yearly: h.Yearly,
	}, s.now())
}

// DeleteHoliday removes an own holiday, or the change to a public one. One that
// repeats every year is saved under its first date.
func (s *Service) DeleteHoliday(h *Holiday) error {
	if h == nil {
		return fmt.Errorf("there is no holiday to delete")
	}
	date, err := s.parseDate(h.Date)
	if err != nil {
		return err
	}
	saved, err := s.db.GetHolidays()
	if err != nil {
		return err
	}
	for _, other := range saved {
		if other.Yearly && !other.Date.After(date) && other.Date.Format("01-02") == date.Format("01-02") {
			date = other.Date
		}
	}
	return s.tracker.DeleteHoliday(date, s.now())
}
