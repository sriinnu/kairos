// Package presets has the leave that is usual in each country. The values are
// starting points to edit, not legal advice: contracts, collective agreements and
// regions differ.
package presets

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kairos/internal/work"
)

//go:embed presets.json
var data []byte

// Preset is one country's starting point.
type Preset struct {
	Country  string    `json:"country"`
	Name     string    `json:"name"`
	Summary  string    `json:"summary"`
	Accounts []Account `json:"accounts"`
	Sources  []Source  `json:"sources"`
}

// Account is leave with its yearly amount in weeks or work days.
type Account struct {
	Type      work.LeaveType `json:"type,omitempty"` // empty for one that isn't built in
	Name      string         `json:"name"`
	Weeks     float64        `json:"weeks,omitempty"`
	Days      float64        `json:"days,omitempty"`
	Accrual   string         `json:"accrual,omitempty"`   // yearly or monthly
	YearStart string         `json:"yearStart,omitempty"` // MM-DD
	CarryDays *float64       `json:"carryDays,omitempty"` // missing for no limit
	Note      string         `json:"note"`
}

type Source struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

var all = func() (list []Preset) {
	if err := json.Unmarshal(data, &list); err != nil {
		panic(err) // the file is part of the program
	}
	return list
}()

// All returns every country, by name.
func All() []Preset { return all }

// For returns the starting point of a country code such as AT.
func For(code string) (*Preset, error) {
	var known []string
	for i := range all {
		if strings.EqualFold(all[i].Country, code) {
			return &all[i], nil
		}
		known = append(known, all[i].Country)
	}
	return nil, fmt.Errorf("there is no starting point for %q (countries: %s)", code, strings.Join(known, ", "))
}
