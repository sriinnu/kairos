package config

import (
	"errors"
	"io"
	"os/exec"
	"slices"
	"testing"
)

func TestKeychainCommand(t *testing.T) {
	// Inspect the prepared command without ever starting a subprocess.
	for _, provider := range []AIProvider{ProviderOpenAI, ProviderClaude, ProviderGemini} {
		out := []byte("synthetic-value")
		got, err := keychainPassword(provider, func(cmd *exec.Cmd) ([]byte, error) {
			want := []string{"/usr/bin/security", "find-generic-password", "-s", "com.sriinnu.kairos.api-key", "-a", string(provider), "-w"}
			if cmd.Path != want[0] || !slices.Equal(cmd.Args, want) || cmd.Env == nil || len(cmd.Env) != 0 || cmd.Stderr != io.Discard || cmd.Cancel == nil || cmd.WaitDelay <= 0 {
				t.Fatal("unsafe Keychain invocation")
			}
			return out, nil
		})
		if err != nil || got != "synthetic-value" {
			t.Fatal("mocked Keychain read failed")
		}
		for _, b := range out {
			if b != 0 {
				t.Fatal("password buffer was not cleared")
			}
		}
	}
	for _, provider := range []AIProvider{ProviderOllama, "", "another-service", "-a"} {
		if _, err := keychainPassword(provider, func(*exec.Cmd) ([]byte, error) { t.Fatal("unapproved lookup"); return nil, nil }); err == nil {
			t.Fatal("unapproved provider accepted")
		}
	}
	got, err := keychainPassword(ProviderClaude, func(*exec.Cmd) ([]byte, error) { return []byte("fake"), errors.New("private") })
	if got != "" || err == nil || err.Error() != "Kairos Keychain entry unavailable" {
		t.Fatal("Keychain failure leaked details")
	}
}
