package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAssistantKeepsTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	before := "# mine\ntimezone: UTC # home\nClaudeAPIKey: secret\nWeeklyGoal: 40\n"
	if err := os.WriteFile(path, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveAssistant(path, Assistant{TimeZone: "Asia/Tokyo", Provider: ProviderClaude}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "# mine\ntimezone: Asia/Tokyo # home\nClaudeAPIKey: secret\nWeeklyGoal: 40\nAIProvider: claude\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
