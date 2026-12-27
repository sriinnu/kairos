//go:build !windows && !darwin

package privatefile

// Keep the existing Unix owner and mode checks outside macOS.
func checkACL(string) error { return nil }
