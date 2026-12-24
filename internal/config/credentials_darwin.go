package config

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"time"
)

func readStoreKey(provider AIProvider) (string, error) {
	return keychainPassword(provider, (*exec.Cmd).Output)
}

func keychainPassword(provider AIProvider, output func(*exec.Cmd) ([]byte, error)) (string, error) {
	if APIKeyEnv(provider) == "" {
		return "", fmt.Errorf("unsupported provider")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// No shell, no secret in argv, and no search for any other application's
	// credentials. The key must have been provisioned expressly for Kairos.
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password",
		"-s", credentialService, "-a", string(provider), "-w")
	// Do not inherit provider tokens or capture diagnostics in an ExitError.
	cmd.Env = []string{}
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	out, err := output(cmd)
	defer clear(out)
	if err != nil {
		return "", fmt.Errorf("Kairos Keychain entry unavailable")
	}
	return string(out), nil
}
