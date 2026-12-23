// Package holidays knows the public holidays of nearly every country and the days of
// Indian festivals, from 2024 to 2031. The dates come from the Python package
// "holidays" 0.111 (github.com/vacanza/holidays), see LICENSE-data. Holidays that
// follow the moon are estimates until they are announced.
package holidays

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed data.json.gz
var data []byte

const dayFormat = "2006-01-02"

// Country is a country with its regions, if they have holidays of their own.
type Country struct {
	Code    string   `json:"code"`
	Name    string   `json:"name"`
	Regions []Region `json:"regions,omitempty"`
}

type Region struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type country struct {
	Name    string            `json:"name"`
	Days    map[string]string `json:"days"` // names by date
	Regions map[string]struct {
		Name string            `json:"name"`
		Add  map[string]string `json:"add"`
		Drop []string          `json:"drop"`
	} `json:"regions"`
}

type calendar struct {
	Countries map[string]country  `json:"countries"`
	Festivals map[string][]string `json:"festivals"`
}

var load = sync.OnceValue(func() calendar {
	var c calendar
	unpacked, err := gzip.NewReader(bytes.NewReader(data))
	if err == nil {
		err = json.NewDecoder(unpacked).Decode(&c)
	}
	if err != nil {
		panic(fmt.Sprintf("holidays: %v", err)) // the data is part of the program
	}
	return c
})

// Countries lists what can be chosen, by name.
func Countries() []Country {
	var result []Country
	for code, c := range load().Countries {
		entry := Country{Code: code, Name: c.Name}
		for regionCode, r := range c.Regions {
			entry.Regions = append(entry.Regions, Region{Code: regionCode, Name: r.Name})
		}
		slices.SortFunc(entry.Regions, func(a, b Region) int { return strings.Compare(a.Name, b.Name) })
		result = append(result, entry)
	}
	slices.SortFunc(result, func(a, b Country) int { return strings.Compare(a.Name, b.Name) })
	return result
}

// Check reports a country or region that isn't known. Neither is needed.
func Check(countryCode, region string) error {
	c, found := load().Countries[countryCode]
	if countryCode != "" && !found {
		return fmt.Errorf("there are no holidays for the country %q", countryCode)
	}
	if _, found := c.Regions[region]; region != "" && !found {
		return fmt.Errorf("there is no region %q in %s", region, c.Name)
	}
	return nil
}

// Days returns the public holidays of a country and region, names by date
// (YYYY-MM-DD).
func Days(countryCode, region string) map[string]string {
	if countryCode == "" {
		return nil
	}
	c := load().Countries[countryCode]
	days := make(map[string]string, len(c.Days))
	for date, name := range c.Days {
		days[date] = name
	}
	r := c.Regions[region]
	for _, date := range r.Drop {
		delete(days, date)
	}
	for date, name := range r.Add {
		days[date] = name
	}
	return days
}

// Festivals returns the next day of each festival from a date on, or with nearest
// the day closest to it, for someone who looks at the past.
func Festivals(from time.Time, nearest bool) map[string]string {
	result := make(map[string]string)
	for name, dates := range load().Festivals {
		best := 400 * 24 * time.Hour // every festival comes back within that time
		for _, date := range dates {
			day, err := time.ParseInLocation(dayFormat, date, from.Location())
			if err != nil {
				continue
			}
			away := day.Sub(from)
			if nearest {
				away = away.Abs()
			}
			if away >= 0 && away < best {
				best, result[name] = away, date
			}
		}
	}
	return result
}
