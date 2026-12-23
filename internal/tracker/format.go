package tracker

import (
	"time"

	"github.com/kairos/internal/work"
)

const formatPreference = "format"

// Format is how weeks and times are shown where the person lives.
type Format struct {
	FirstDay time.Weekday `json:"firstDay"` // 0 is Sunday
	Hours12  bool         `json:"hours12"`  // 5:30 PM instead of 17:30
}

func (t *Tracker) loadFormat() error {
	t.format = Format{FirstDay: time.Monday}
	if _, err := t.db.GetPreference(formatPreference, &t.format); err != nil {
		return err
	}
	return work.SetFirstDay(t.format.FirstDay)
}

func (t *Tracker) Format() Format { return t.format }

func (t *Tracker) SetFormat(f Format, now time.Time) error {
	if err := work.SetFirstDay(f.FirstDay); err != nil {
		return err
	}
	if err := t.db.SetPreference(formatPreference, f); err != nil {
		return err
	}
	return t.Load(now)
}
