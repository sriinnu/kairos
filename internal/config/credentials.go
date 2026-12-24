package config

import (
	"os"
	"strings"
)

// APIKeyEnv is the only environment variable Kairos reads for a given provider.
func APIKeyEnv(provider AIProvider) string {
	switch provider {
	case ProviderOpenAI:
		return "OPENAI_API_KEY"
	case ProviderClaude:
		return "ANTHROPIC_API_KEY"
	case ProviderGemini:
		return "GEMINI_API_KEY"
	default:
		return ""
	}
}

// ResolveAPIKey returns the effective key and a safe source description. It
// never copies an environment or credential-store value into the YAML config.
// When the store is opted into, do not silently fall back to a stale YAML key.
func (c *Config) ResolveAPIKey() (string, string) {
	return c.resolveAPIKey(readStoreKey)
}

func (c *Config) resolveAPIKey(lookup func(AIProvider) (string, error)) (string, string) {
	env := APIKeyEnv(c.AIProvider)
	if env == "" {
		return "", "not applicable"
	}
	if key := strings.TrimSpace(os.Getenv(env)); key != "" {
		return key, "environment (" + env + ")"
	}
	if c.CredentialStore {
		if key, err := lookup(c.AIProvider); err == nil && strings.TrimSpace(key) != "" {
			return strings.TrimSpace(key), "credential store"
		}
		return "", "credential store unavailable or empty"
	}
	var key string
	switch c.AIProvider {
	case ProviderOpenAI:
		key = c.OpenAIAPIKey
	case ProviderClaude:
		key = c.ClaudeAPIKey
	case ProviderGemini:
		key = c.GeminiAPIKey
	}
	if key = strings.TrimSpace(key); key != "" {
		return key, "config file"
	}
	return "", "not set"
}

// GetAPIKey returns the effective key for the selected provider.
func (c *Config) GetAPIKey() string {
	key, _ := c.ResolveAPIKey()
	return key
}

// APIKeyStatus describes the connection without revealing the key.
func (c *Config) APIKeyStatus() string {
	return c.apiKeyStatus(readStoreKey)
}

func (c *Config) apiKeyStatus(lookup func(AIProvider) (string, error)) string {
	if c.AIProvider == ProviderOllama {
		return "local (no API key)"
	}
	key, source := c.resolveAPIKey(lookup)
	if key == "" {
		if source == "not set" {
			return "API key not set"
		}
		return "API key not set (" + source + ")"
	}
	return "API key set (" + source + "), not verified"
}

// All native store lookups are limited to these Kairos-owned entries.
const credentialService = "com.sriinnu.kairos.api-key"
