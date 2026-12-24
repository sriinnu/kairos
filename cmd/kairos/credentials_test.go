package main

import (
	"strings"
	"testing"

	"github.com/kairos/internal/config"
)

func TestAIConnectionSummaryDoesNotPrintKeys(t *testing.T) {
	for _, tc := range []struct {
		provider config.AIProvider
		env      string
	}{
		{config.ProviderOpenAI, "OPENAI_API_KEY"},
		{config.ProviderClaude, "ANTHROPIC_API_KEY"},
		{config.ProviderGemini, "GEMINI_API_KEY"},
	} {
		t.Run(string(tc.provider), func(t *testing.T) {
			const key = "sentinel-must-not-be-printed"
			t.Setenv(tc.env, key)
			cfg := &config.Config{AIProvider: tc.provider}
			status := aiConnectionSummary(cfg)
			if !strings.Contains(status, "API key set (environment ("+tc.env+"))") ||
				strings.Contains(status, key) || !strings.Contains(status, "not verified") {
				t.Fatal("CLI status is incorrect or contains a key")
			}
			t.Setenv(tc.env, "")
			if status := aiConnectionSummary(cfg); !strings.Contains(status, "API key not set") {
				t.Fatal("missing credential was not reported")
			}
			cfg.OpenAIAPIKey, cfg.ClaudeAPIKey, cfg.GeminiAPIKey = key, key, key
			status = aiConnectionSummary(cfg)
			if !strings.Contains(status, "API key set (config file)") || strings.Contains(status, key) || !strings.Contains(status, "not verified") {
				t.Fatal("CLI status leaked or omitted config key source")
			}
		})
	}
}
