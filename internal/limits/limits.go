// Package limits has the working time limits that are usual in each country, with
// where they come from. They are hints to edit, not legal advice: contracts,
// collective agreements, regions and kinds of work differ.
package limits

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

//go:embed limits.json
var data []byte

// Limits are all in minutes. Zero or an empty list means that there is none.
type Limits struct {
	Day      int       `json:"day,omitempty"`
	Week     int       `json:"week,omitempty"`
	Averages []Average `json:"averages,omitempty"`
	Rest     int       `json:"rest,omitempty"` // between two days of work
	Breaks   []Break   `json:"breaks,omitempty"`
	// Overtime says that Day and Week are the normal hours, and that longer ones
	// are allowed as overtime.
	Overtime bool `json:"overtime,omitempty"`
}

// Average is a limit for the hours a week over several weeks.
type Average struct {
	Minutes int `json:"minutes"`
	Weeks   int `json:"weeks"`
}

// Break is needed when more than After is worked. Pauses shorter than Part don't
// count toward it.
type Break struct {
	After   int `json:"after"`
	Minutes int `json:"minutes"`
	Part    int `json:"part"`
}

// Country is what applies in a country.
type Country struct {
	Code string   `json:"country"`
	Name string   `json:"name"`
	Also []string `json:"also,omitempty"` // other countries with the same limits
	// Optional limits cover only some jobs, so they need to be chosen.
	Optional bool     `json:"optional,omitempty"`
	Limits   Limits   `json:"limits"`
	Note     string   `json:"note"`
	Sources  []Source `json:"sources"`
}

type Source struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

var all = func() (list []Country) {
	if err := json.Unmarshal(data, &list); err != nil {
		panic(err) // the file is part of the program
	}
	return list
}()

// All returns every entry, by name, and the one for the rest of the EU last.
func All() []Country { return all }

// For returns the entry for a country code, or nil if its limits aren't known.
func For(code string) *Country {
	for i := range all {
		if strings.EqualFold(all[i].Code, code) || slices.Contains(all[i].Also, strings.ToUpper(code)) {
			return &all[i]
		}
	}
	return nil
}

// BreakFor is the longest break that this much work needs, or nil.
func (l Limits) BreakFor(worked int) *Break {
	var needed *Break
	for i := range l.Breaks {
		if b := &l.Breaks[i]; worked > b.After && (needed == nil || b.Minutes > needed.Minutes) {
			needed = b
		}
	}
	return needed
}

// Check reports a limit that can't be meant.
func (l Limits) Check() error {
	const hour, day, week = 60, 24 * 60, 7 * 24 * 60
	switch {
	case l.Day != 0 && (l.Day < hour || l.Day > day):
		return fmt.Errorf("the limit for a day must be between 1 and 24 hours")
	case l.Week != 0 && (l.Week < hour || l.Week > week):
		return fmt.Errorf("the limit for a week must be between 1 and 168 hours")
	case l.Rest != 0 && (l.Rest < hour || l.Rest > day):
		return fmt.Errorf("the rest between days must be between 1 and 24 hours")
	case len(l.Averages) > 5 || len(l.Breaks) > 5:
		return fmt.Errorf("there are too many limits")
	}
	for _, a := range l.Averages {
		if a.Minutes < hour || a.Minutes > week || a.Weeks < 2 || a.Weeks > 52 {
			return fmt.Errorf("an average needs 1 to 168 hours a week over 2 to 52 weeks")
		}
	}
	for _, b := range l.Breaks {
		if b.After < hour || b.After > day || b.Minutes < 1 || b.Minutes > 4*hour || b.Part < 0 || b.Part > b.Minutes {
			return fmt.Errorf("a break needs 1 to 240 minutes, after 1 to 24 hours of work")
		}
	}
	return nil
}
