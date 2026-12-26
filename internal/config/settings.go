package config

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/kairos/internal/work"
	"gopkg.in/yaml.v3"
)

// Settings are the part of the config that belongs to the person and not to one
// computer. API keys, the path of the database and the address of Ollama are left
// out on purpose.
type Settings struct {
	Schedule        work.Schedule    `json:"schedule"`
	LeaveTowardGoal []work.LeaveType `json:"leaveTowardGoal"`
	VacationDays    float64          `json:"vacationDays"`
	// TimeZone is empty when Kairos uses the one of the computer.
	TimeZone    string     `json:"timeZone,omitempty"`
	AutoArchive bool       `json:"autoArchive"`
	AIProvider  AIProvider `json:"aiProvider"`
	OllamaModel string     `json:"ollamaModel"`
	OpenAIModel string     `json:"openAIModel"`
	ClaudeModel string     `json:"claudeModel"`
	GeminiModel string     `json:"geminiModel"`
}

func (c *Config) Settings() Settings {
	s := Settings{
		Schedule: c.Schedule(), LeaveTowardGoal: c.LeaveTowardGoal, VacationDays: c.VacationDays, TimeZone: c.TimeZone,
		AutoArchive: c.AutoArchive, AIProvider: c.AIProvider,
		OllamaModel: c.OllamaModel, OpenAIModel: c.OpenAIModel, ClaudeModel: c.ClaudeModel, GeminiModel: c.GeminiModel,
	}
	if strings.EqualFold(s.TimeZone, "local") {
		s.TimeZone = ""
	}
	return s
}

// Check reports a setting that Kairos couldn't work with.
func (s Settings) Check() error {
	for _, model := range []string{s.OllamaModel, s.OpenAIModel, s.ClaudeModel, s.GeminiModel} {
		if strings.IndexFunc(model, work.IsDisplayControl) >= 0 {
			return errors.New("model names can't contain control characters")
		}
	}
	for _, t := range s.LeaveTowardGoal {
		if _, err := work.ParseLeaveType(string(t)); err != nil {
			return err
		}
	}
	return s.Schedule.Validate()
}

// SaveSettings changes only these settings in the config file. An empty time zone
// leaves the one that is set.
func SaveSettings(s Settings) error { return saveSettings(getConfigPath(), s) }

func saveSettings(path string, s Settings) error {
	return editConfig(path, func(settings *yaml.Node) {
		setSchedule(settings, s.Schedule)
		leave := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		for _, t := range s.LeaveTowardGoal {
			leave.Content = append(leave.Content, scalar(string(t)))
		}
		setValue(settings, leave, "LeaveTowardGoal")
		setValue(settings, scalar(number(math.Max(0, s.VacationDays))), "VacationDays")
		if s.TimeZone != "" {
			setValue(settings, quoted(s.TimeZone), "TimeZone", "TimeZoneLocal", "TZ")
		}
		setValue(settings, scalar(strconv.FormatBool(s.AutoArchive)), "AutoArchive")
		for _, text := range []struct {
			value string
			names []string
		}{
			{string(s.AIProvider), []string{"AIProvider", "Provider"}},
			{s.OllamaModel, []string{"OllamaModel"}},
			{s.OpenAIModel, []string{"OpenAIModel"}},
			{s.ClaudeModel, []string{"ClaudeModel"}},
			{s.GeminiModel, []string{"GeminiModel"}},
		} {
			if text.value != "" {
				setValue(settings, quoted(text.value), text.names...)
			}
		}
	})
}

func quoted(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}
