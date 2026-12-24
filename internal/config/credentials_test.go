package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAPIKeyPrecedenceAndSource(t *testing.T) {
	for _, env := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY"} {
		t.Setenv(env, "")
	}
	for _, tc := range []struct {
		provider AIProvider
		env      string
	}{
		{ProviderOpenAI, "OPENAI_API_KEY"},
		{ProviderClaude, "ANTHROPIC_API_KEY"},
		{ProviderGemini, "GEMINI_API_KEY"},
	} {
		t.Run(string(tc.provider), func(t *testing.T) {
			cfg := &Config{AIProvider: tc.provider}
			const envKey = "sentinel-environment-key"
			t.Setenv(tc.env, envKey)
			key, source := cfg.ResolveAPIKey()
			if key != envKey || source != "environment ("+tc.env+")" || !cfg.IsConfigured() {
				t.Fatal("environment-only key not resolved")
			}
			// Even an opted-in store is not opened when an environment key wins.
			cfg.CredentialStore = true
			key, _ = cfg.resolveAPIKey(func(AIProvider) (string, error) {
				t.Fatal("credential store opened despite environment override")
				return "", nil
			})
			if key != envKey {
				t.Fatal("environment did not override store")
			}
			cfg.CredentialStore = false
			const legacy = "sentinel-file-key"
			cfg.OpenAIAPIKey, cfg.ClaudeAPIKey, cfg.GeminiAPIKey = legacy, legacy, legacy
			if cfg.GetAPIKey() != envKey {
				t.Fatal("environment did not override config")
			}
			if strings.Contains(cfg.APIKeyStatus(), envKey) {
				t.Fatal("status disclosed a key")
			}
			t.Setenv(tc.env, "   ")
			key, source = cfg.ResolveAPIKey()
			if key != "sentinel-file-key" || source != "config file" {
				t.Fatal("blank environment did not fall back to config")
			}
			cfg.CredentialStore = true
			key, source = cfg.resolveAPIKey(func(p AIProvider) (string, error) {
				if p != tc.provider {
					t.Fatal("wrong store entry queried")
				}
				return "sentinel-store-key", nil
			})
			if key != "sentinel-store-key" || source != "credential store" {
				t.Fatal("opt-in store did not override legacy file")
			}
			unavailable := func(AIProvider) (string, error) {
				return "", errors.New("sentinel-secret-in-store-error")
			}
			if got := cfg.apiKeyStatus(unavailable); !strings.Contains(got, "credential store unavailable") || strings.Contains(got, "sentinel") {
				t.Fatal("unsafe or misleading store failure status")
			}
			if got := cfg.apiKeyStatus(func(AIProvider) (string, error) { return "synthetic-store-value", nil }); got != "API key set (credential store), not verified" {
				t.Fatal("unexpected store status")
			}
			key, source = cfg.resolveAPIKey(unavailable)
			if key != "" || strings.Contains(source, "sentinel") {
				t.Fatal("store failure exposed data or fell back to old key")
			}
			cfg = &Config{AIProvider: tc.provider}
			if cfg.IsConfigured() || cfg.APIKeyStatus() != "API key not set" {
				t.Fatal("missing credential reported as configured")
			}
		})
	}
	cfg := &Config{AIProvider: ProviderOllama, OllamaURL: "http://localhost:11434", CredentialStore: true}
	t.Setenv("OPENAI_API_KEY", "sentinel-ignored-key")
	key, _ := cfg.resolveAPIKey(func(AIProvider) (string, error) {
		t.Fatal("local provider must not touch the OS store")
		return "", nil
	})
	if key != "" || !cfg.IsConfigured() || cfg.APIKeyStatus() != "local (no API key)" {
		t.Fatal("Ollama should remain keyless")
	}
}

func TestCredentialSettingsCannotBeAmbiguousOrShared(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, input := range []string{
		"credential_store: true\nCredentialStore: false",
		"Provider: openai\nAIProvider: gemini",
		"ClaudeAPIKey: &secret synthetic-value\nClaudeModel: *secret",
		"GeminiAPIKey: synthetic-value\ngemini_api_key: other",
		"OpenAIAPIKey: synthetic-value\n---\nCredentialStore: true",
		"OpenAIAPIKey: [synthetic-value]",
		"OpenAIAPIKey: !!binary synthetic-value",
	} {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		for _, err := range []error{loadConfigFile(path, &Config{}), saveAssistant(path, Assistant{TimeZone: "UTC"})} {
			if err == nil || strings.Contains(err.Error(), "synthetic") {
				t.Fatal("invalid config accepted or disclosed")
			}
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != input {
			t.Fatal("invalid config was changed")
		}
	}
}

func TestRefuseLinkedOrNonRegularConfig(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Link(target, path); err != nil {
		t.Fatal(err)
	}
	reject := func() {
		t.Helper()
		if _, err := readPrivateConfig(path); err == nil {
			t.Fatal("unsafe read allowed")
		}
		if err := saveAssistant(path, Assistant{Provider: ProviderGemini}); err == nil {
			t.Fatal("unsafe replacement allowed")
		}
	}
	reject()
	if after, err := os.Stat(target); err != nil || after.Mode() != before.Mode() {
		t.Fatal("changed linked file permissions")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	reject()
}

func TestAtomicReplacementAndFailedEditCleanup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := saveAssistant(path, Assistant{TimeZone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	dir, err := configDir(path)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	name := filepath.Base(path)
	_, old, err := readConfigAt(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveAssistant(path, Assistant{TimeZone: "Asia/Tokyo"}); err != nil {
		t.Fatal(err)
	}
	next, err := os.Stat(path)
	if err != nil || os.SameFile(old, next) {
		t.Fatal("save must replace the inode")
	}
	for _, previous := range []os.FileInfo{old, nil} {
		if err := replacePrivateConfig(dir, name, previous, []byte("stale")); err == nil {
			t.Fatal("stale writer replaced newer config")
		}
	}
	if data, err := readPrivateConfig(path); err != nil || !strings.Contains(string(data), "Asia/Tokyo") {
		t.Fatal("lost newer edit")
	}
	if temps, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".config-*.tmp")); err != nil || len(temps) > 0 {
		t.Fatal("failed save left temporary data")
	}
}

func TestConcurrentConfigPreservesMachineSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	const local = "CredentialStore: true\nClaudeAPIKey: synthetic-original\n"
	if err := os.WriteFile(path, []byte(local), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "")
	var group sync.WaitGroup
	for _, update := range []Assistant{{TimeZone: "Asia/Tokyo"}, {Provider: ProviderClaude}, {OllamaModel: "local-model"}} {
		group.Go(func() {
			if err := saveAssistant(path, update); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	cfg := &Config{}
	if err := loadConfigFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.TimeZone != "Asia/Tokyo" || cfg.AIProvider != ProviderClaude || cfg.OllamaModel != "local-model" || !cfg.CredentialStore {
		t.Fatal("lost concurrent config update")
	}
	const fake = "synthetic-store-value"
	key, src := cfg.resolveAPIKey(func(AIProvider) (string, error) { return fake, nil })
	if key != fake || src != "credential store" {
		t.Fatal("store key not selected")
	}
	if err := saveSettings(path, cfg.Settings()); err != nil {
		t.Fatal(err)
	}
	data, err := readPrivateConfig(path)
	if err != nil || strings.Contains(string(data), fake) || !strings.Contains(string(data), local) {
		t.Fatal("settings changed machine credentials")
	}
	for _, empty := range []string{"", "  \t\n"} {
		key, src := cfg.resolveAPIKey(func(AIProvider) (string, error) { return empty, nil })
		if key != "" || !strings.Contains(src, "unavailable") {
			t.Fatal("empty native credential fell back to plaintext")
		}
	}
}

func TestPrivateConfigReadAndWrite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode assertions; Windows ACLs are separate")
	}
	path := filepath.Join(t.TempDir(), ".kairos", "config.yaml")
	if err := saveAssistant(path, Assistant{Provider: ProviderOpenAI}); err != nil {
		t.Fatal(err)
	}
	requirePrivate := func() {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("config permissions = %o, want 0600", info.Mode().Perm())
		}
	}
	requirePrivate()
	const fileKey = "sentinel-disk-only-key"
	if err := os.WriteFile(path, []byte("# keep me\nOpenAIAPIKey: "+fileKey+"\nAIProvider: openai\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	cfg := getDefaultConfig()
	if err := loadConfigFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	requirePrivate()
	if cfg.OpenAIAPIKey != fileKey {
		t.Fatal("legacy key was not preserved")
	}
	t.Setenv("OPENAI_API_KEY", "sentinel-env-only-key")
	if cfg.GetAPIKey() != "sentinel-env-only-key" {
		t.Fatal("environment override not resolved")
	}
	// A stale, world-readable .new file must never be reused.
	stale := path + ".new"
	if err := os.WriteFile(stale, []byte("unrelated"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	if err := saveSchedule(path, cfg.Schedule()); err != nil {
		t.Fatal(err)
	}
	requirePrivate()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "sentinel-env-only-key") ||
		!strings.Contains(string(data), fileKey) || !strings.Contains(string(data), "# keep me") {
		t.Fatal("save lost the legacy key/comment or persisted environment credentials")
	}
	if old, err := os.ReadFile(stale); err != nil || string(old) != "unrelated" {
		t.Fatal("predictable temporary file was reused")
	}
	temps, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".config-*.tmp"))
	if err != nil || len(temps) != 0 {
		t.Fatal("temporary config files were not cleaned up")
	}
}

func TestConfigRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "unrelated.yaml")
	if err := os.WriteFile(target, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.yaml")
	if err := os.Symlink(target, path); err != nil {
		const privilegeNotHeld = syscall.Errno(1314) // ERROR_PRIVILEGE_NOT_HELD
		if runtime.GOOS == "windows" && errors.Is(err, privilegeNotHeld) {
			t.Skip("Windows symlink privilege unavailable")
		}
		t.Fatal(err)
	}
	if _, err := readPrivateConfig(path); err == nil {
		t.Fatal("read accepted symlink")
	}
	if err := saveAssistant(path, Assistant{Provider: ProviderGemini}); err == nil {
		t.Fatal("save accepted symlink")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "unrelated" {
		t.Fatal("unrelated file changed")
	}
}

func TestConfigErrorsAndJSONDoNotExposeAPIKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	const sentinel = "sentinel-invalid-yaml-sentinel"
	// Duplicate YAML keys and invalid leave values can otherwise be echoed by
	// the YAML decoder or configuration validation.
	for _, raw := range []string{
		sentinel + ": first\n" + sentinel + ": second\n",
		"LeaveTowardGoal: [" + sentinel + "]\n",
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		err := loadConfigFile(path, getDefaultConfig())
		if err == nil || strings.Contains(err.Error(), sentinel) {
			t.Fatal("invalid configuration accepted or credential-like text exposed")
		}
	}
	if err := os.WriteFile(path, []byte("OpenAIAPIKey: ["+sentinel+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveAssistant(path, Assistant{Provider: ProviderOpenAI}); err == nil || strings.Contains(err.Error(), sentinel) {
		t.Fatal("invalid YAML accepted or exposed by save")
	}
	cfg := &Config{OpenAIAPIKey: sentinel, ClaudeAPIKey: sentinel, GeminiAPIKey: sentinel, CredentialStore: true}
	if strings.Contains(fmt.Sprintf("%+v %#v", cfg, *cfg), sentinel) {
		t.Fatal("formatted config disclosed credential")
	}
	b, err := json.Marshal(cfg)
	if err != nil || strings.Contains(string(b), sentinel) {
		t.Fatal("Config JSON disclosed a credential")
	}
	y, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{b, y} {
		lower := strings.ToLower(string(data))
		if strings.Contains(lower, sentinel) || strings.Contains(lower, "apikey") || strings.Contains(lower, "credentialstore") {
			t.Fatal("serialized config includes local authentication")
		}
	}
}

func TestPrivateConfigDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("# private settings\n# keep this too\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveAssistant(path, Assistant{TimeZone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "# private settings\n# keep this too") {
		t.Fatal("comment-only config lost comments")
	}
	if runtime.GOOS == "windows" {
		return
	}
	link := filepath.Join(t.TempDir(), ".kairos")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	assertUnsafe := func(file string) {
		t.Helper()
		if _, err := readPrivateConfig(file); err == nil {
			t.Fatal("unsafe directory read")
		}
		if err := saveAssistant(file, Assistant{TimeZone: "Asia/Tokyo"}); err == nil {
			t.Fatal("unsafe directory write")
		}
	}
	assertUnsafe(filepath.Join(link, "config.yaml"))
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	assertUnsafe(path)
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
}
