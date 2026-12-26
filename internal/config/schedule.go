package config

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/kairos/internal/privatefile"
	"github.com/kairos/internal/work"
	"gopkg.in/yaml.v3"
)

// Schedule is the plan for each day. If the hours per day are missing or don't
// add up to the weekly goal, they are worked out from it.
func (c *Config) Schedule() work.Schedule {
	weekly := c.WeeklyGoal
	if weekly <= 0 {
		weekly = work.WeeklyGoalHours
	}
	s := work.EvenSchedule(weekly)
	if weekly == work.WeeklyGoalHours {
		s = work.NewSchedule(weekly, work.DefaultDailyHours)
	}

	withDays := s
	if len(c.DayHours) == len(s.Days) {
		for i, hours := range c.DayHours {
			withDays.Days[i].Hours = hours
		}
		if withDays.Validate() == nil && math.Abs(withDays.WeeklyHours()-weekly) < 0.01 {
			s = withDays
		}
	}
	if len(c.DayLunch) == len(s.Days) {
		for i, lunch := range c.DayLunch {
			s.Days[i].Lunch = lunch
		}
	}
	withLunch := s
	withLunch.LunchStart, withLunch.LunchEnd = c.LunchStart, c.LunchEnd
	if withLunch.Validate() == nil {
		return withLunch
	}
	return s
}

// SaveSchedule changes only these settings in the config file. Everything else
// in it, such as comments and API keys, stays as it is.
func SaveSchedule(s work.Schedule) error { return saveSchedule(getConfigPath(), s) }

func saveSchedule(path string, s work.Schedule) error {
	return editConfig(path, func(settings *yaml.Node) { setSchedule(settings, s) })
}

func setSchedule(settings *yaml.Node, s work.Schedule) {
	hours := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	lunch := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, day := range s.Days {
		hours.Content = append(hours.Content, scalar(number(day.Hours)))
		lunch.Content = append(lunch.Content, scalar(strconv.FormatBool(day.Lunch)))
	}
	setValue(settings, scalar(number(s.WeeklyHours())), "WeeklyGoal", "WeeklyHours")
	setValue(settings, hours, "DayHours")
	setValue(settings, lunch, "DayLunch")
	setValue(settings, scalar(s.LunchStart), "LunchStart")
	setValue(settings, scalar(s.LunchEnd), "LunchEnd")
}

// Assistant is the choice of time zone and AI provider. Empty fields stay as they
// are in the config file.
type Assistant struct {
	TimeZone    string
	Provider    AIProvider
	OllamaURL   string
	OllamaModel string
}

// SaveAssistant changes only these settings in the config file.
func SaveAssistant(a Assistant) error { return saveAssistant(getConfigPath(), a) }

func saveAssistant(path string, a Assistant) error {
	return editConfig(path, func(settings *yaml.Node) {
		for _, setting := range []struct {
			value string
			names []string
		}{
			{a.TimeZone, []string{"TimeZone", "tz", "timezonelocal"}},
			{string(a.Provider), []string{"AIProvider", "Provider"}},
			{a.OllamaURL, []string{"OllamaURL"}},
			{a.OllamaModel, []string{"OllamaModel"}},
		} {
			if setting.value != "" {
				setValue(settings, scalar(setting.value), setting.names...)
			}
		}
	})
}

// Path is where the config file is, or will be.
func Path() string { return getConfigPath() }

// ParseTimeZone reads a name such as Europe/Vienna or an offset such as UTC+01:00.
func ParseTimeZone(name string) (*time.Location, bool) { return parseTimezone(name) }

// Serialize edits within the browser host or MCP process.
var configEdits sync.Mutex

// editConfig changes settings in the config file and keeps the rest of it.
func editConfig(path string, change func(settings *yaml.Node)) error {
	configEdits.Lock()
	defer configEdits.Unlock()
	if err := privatefile.EnsureDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	dir, err := configDir(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(path)
	data, previous, err := readConfigAt(dir, name)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	doc, _, err := decodeConfig(data)
	if err != nil {
		return err
	}
	change(doc.Content[0])

	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(doc); err != nil {
		return fmt.Errorf("could not encode config")
	}
	if err := encoder.Close(); err != nil {
		return fmt.Errorf("could not encode config")
	}
	return replacePrivateConfig(dir, name, previous, out.Bytes())
}

func number(f float64) string {
	return strconv.FormatFloat(math.Round(f*10000)/10000, 'f', -1, 64)
}

func scalar(value string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Value: value} }

// setValue changes a setting under any of its names, or adds it under the first.
func setValue(settings, value *yaml.Node, names ...string) {
	for i := 0; i+1 < len(settings.Content); i += 2 {
		for _, name := range names {
			if normalizeKey(settings.Content[i].Value) == normalizeKey(name) {
				old := settings.Content[i+1]
				value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
				settings.Content[i+1] = value
				return
			}
		}
	}
	settings.Content = append(settings.Content, scalar(names[0]), value)
}
