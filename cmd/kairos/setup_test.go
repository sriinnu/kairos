package main

import (
	"io"
	"math"
	"strings"
	"testing"

	"github.com/kairos/internal/config"
	"github.com/kairos/internal/work"
)

func TestAskSetup(t *testing.T) {
	current := &config.Config{TimeZone: "Europe/Vienna", AIProvider: config.ProviderOllama, OllamaURL: "http://localhost:11434", OllamaModel: "llama3.2"}
	for name, c := range map[string]struct {
		answers string
		want    setupChoice
		save    bool
		fails   bool
	}{
		"enter keeps everything": {"\n\n\n\n\n\n", setupChoice{config.Assistant{TimeZone: "Europe/Vienna", OllamaURL: "http://localhost:11434", OllamaModel: "llama3.2"}, "ollama", 38.5}, true, false},
		"asks again":             {"many\n40,5\nMars/Base\nAsia/Tokyo\nClaude\ny\n", setupChoice{config.Assistant{TimeZone: "Asia/Tokyo"}, "Claude", 40.5}, true, false},
		"no":                     {"40\n\nclaude\nno\n", setupChoice{config.Assistant{TimeZone: "Europe/Vienna"}, "claude", 40}, false, false},
		"input ends early":       {"40\n", setupChoice{}, false, true},
	} {
		choice := setupChoice{goal: 38.5}
		save, err := askSetup(strings.NewReader(c.answers), io.Discard, current, &choice)
		if (err != nil) != c.fails {
			t.Errorf("%s: %v", name, err)
		} else if !c.fails && (save != c.save || choice != c.want) {
			t.Errorf("%s: got %+v, %v", name, choice, save)
		}
	}
}

func TestSetupReplacesRemoteOllamaHTTP(t *testing.T) {
	current := &config.Config{
		TimeZone: "Europe/Vienna", AIProvider: config.ProviderOllama,
		OllamaURL: "http://old.example", OllamaModel: "llama3.2",
	}
	choice := setupChoice{goal: 38.5}
	var out strings.Builder
	input := "\n\n\n\nhttp://other.example\nhttps://models.example\n\n\n"
	save, err := askSetup(strings.NewReader(input), &out, current, &choice)
	if err != nil || !save || choice.OllamaURL != "https://models.example" || choice.OllamaModel != current.OllamaModel {
		t.Fatalf("setup did not replace the old address: %v, %v, %+v", save, err, choice)
	}
	if strings.Contains(out.String(), "old.example") || !strings.Contains(out.String(), "HTTPS") {
		t.Errorf("expected safe setup guidance: %s", out.String())
	}
}

func TestWithWeeklyHours(t *testing.T) {
	usual := work.NewSchedule(38.5, 8.25)
	for _, hours := range []float64{40, 37.5, 20, 33.33} {
		got := withWeeklyHours(usual, hours)
		if math.Abs(got.WeeklyHours()-hours) > 0.001 || got.Validate() != nil || got.Days[5].Hours != 0 || got.Days[4].Lunch {
			t.Errorf("%g hours: %v", hours, got)
		}
		if back := withWeeklyHours(got, 38.5); back != usual {
			t.Errorf("back from %g: %v", hours, back)
		}
	}
}
