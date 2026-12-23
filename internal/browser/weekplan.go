package browser

import (
	"time"

	"github.com/kairos/internal/report"
)

// WeekPlan is how the hours to work in a week come about: planned hours minus
// holidays and leave, also on days that are still to come.
type WeekPlan struct {
	PlannedSeconds int64    `json:"plannedSeconds"` // as if nothing were off
	Off            []DayOff `json:"off"`
	GoalSeconds    int64    `json:"goalSeconds"`
	// Days are the days with something to work, with how much.
	Days []PlanDay `json:"days"`
}

// DayOff is a holiday or a kind of leave. Kind is public, own, vacation, sick or
// time_off.
type DayOff struct {
	Kind    string   `json:"kind"`
	Label   string   `json:"label"`
	Seconds int64    `json:"seconds"`
	Dates   []string `json:"dates"`
}

type PlanDay struct {
	Date    string `json:"date"`
	Seconds int64  `json:"seconds"`
}

// weekPlan is the plan of the week that day is in.
func (s *Service) weekPlan(day time.Time) (*WeekPlan, error) {
	plan, err := s.tracker.WeekPlan(report.WeekStart(day))
	if err != nil {
		return nil, err
	}
	result := &WeekPlan{
		PlannedSeconds: int64(plan.Planned) * 60, GoalSeconds: int64(plan.Goal()) * 60, Off: []DayOff{}, Days: []PlanDay{},
	}
	for _, off := range plan.Off {
		entry := DayOff{Kind: string(off.Leave) + string(off.Holiday), Label: off.Label, Seconds: int64(off.Minutes) * 60}
		for _, date := range off.Days {
			entry.Dates = append(entry.Dates, dayKey(date))
		}
		result.Off = append(result.Off, entry)
	}
	for _, d := range plan.Days {
		result.Days = append(result.Days, PlanDay{Date: dayKey(d.Date), Seconds: int64(d.Minutes) * 60})
	}
	return result, nil
}
