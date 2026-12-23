package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kairos/internal/work"
	"gopkg.in/yaml.v3"
)

func TestSaveSettingsKeepsWhatBelongsToTheComputer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(path, []byte("# mine\nDatabasePath: /here/data.db\nClaudeAPIKey: secret\nweekly_goal: 40\nTimeZone: Asia/Kolkata\n"), 0600)
	s := Settings{
		Schedule: work.NewSchedule(38.5, 8.25), LeaveTowardGoal: []work.LeaveType{}, VacationDays: 25, AIProvider: ProviderClaude, ClaudeModel: "123",
	}
	if err := saveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{"# mine", "/here/data.db", "secret", "Asia/Kolkata"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%q is gone:\n%s", want, data)
		}
	}
	var raw map[string]interface{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	cfg := getDefaultConfig()
	if err := applyConfigMap(cfg, raw); err != nil {
		t.Fatal(err)
	}
	got := cfg.Settings()
	if got.Schedule != s.Schedule || got.VacationDays != 25 || len(got.LeaveTowardGoal) != 0 || got.ClaudeModel != "123" || got.AIProvider != ProviderClaude {
		t.Errorf("got %+v\n%s", got, data)
	}
}
