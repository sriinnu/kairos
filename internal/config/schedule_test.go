package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kairos/internal/work"
	"gopkg.in/yaml.v3"
)

func readSchedule(t *testing.T, path string) (work.Schedule, string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]interface{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	cfg := getDefaultConfig()
	if err := applyConfigMap(cfg, raw); err != nil {
		t.Fatal(err)
	}
	return cfg.Schedule(), string(data)
}

func TestSaveScheduleKeepsTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".kairos", "config.yaml")
	want := work.NewSchedule(42.3, 8.7)
	want.Days[5].Hours, want.Days[2].Lunch = 3, false
	want.LunchStart, want.LunchEnd = "11:30", "12:15"
	if err := saveSchedule(path, want); err != nil {
		t.Fatal(err)
	}
	if got, _ := readSchedule(t, path); got != want {
		t.Fatalf("new file: schedule = %+v", got)
	}

	before := "# mine\nweekly_goal: 38.5 # Austria\nOpenAIAPIKey: abc\nLeaveTowardGoal: [sick]\n"
	if err := os.WriteFile(path, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveSchedule(path, want); err != nil {
		t.Fatal(err)
	}
	got, after := readSchedule(t, path)
	if got != want {
		t.Fatalf("schedule = %+v", got)
	}
	for _, text := range []string{"# mine", "weekly_goal: 45.3 # Austria", "OpenAIAPIKey: abc", "LeaveTowardGoal: [sick]"} {
		if !strings.Contains(after, text) {
			t.Errorf("no %q in:\n%s", text, after)
		}
	}
}

func TestScheduleFromConfig(t *testing.T) {
	for want, cfg := range map[string]Config{
		"Mon-Thu 8.25h, Fri 5.5h | Lunch 12:00-12:30 (not Fri)": {WeeklyGoal: 38.5},
		"Mon-Fri 8h | Lunch 12:00-12:30 (not Fri)":              {WeeklyGoal: 40, LunchStart: "nonsense"},
		// The hours per day don't fit the weekly goal.
		"Mon-Fri 6h | Lunch 13:00-14:00": {
			WeeklyGoal: 30, DayHours: []float64{8, 8, 8, 8, 8, 0, 0}, LunchStart: "13:00", LunchEnd: "14:00",
			DayLunch: []bool{true, true, true, true, true, true, true},
		},
		"Mon-Tue 9h, Thu 9h, Sat 4.5h | Lunch 12:00-12:30 (not Mon, Tue, Thu, Sat)": {
			WeeklyGoal: 31.5, DayHours: []float64{9, 9, 0, 9, 0, 4.5, 0}, DayLunch: make([]bool, 7),
		},
	} {
		if got := cfg.Schedule().String(); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}
