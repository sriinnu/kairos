package mcp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLocalTokenIsPrivateAndPersistent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	first, err := localToken()
	if err != nil || len(first) < 26 {
		t.Fatalf("initial token: %v", err)
	}
	second, err := localToken()
	if err != nil || first != second {
		t.Fatalf("restart changed token: %v", err)
	}
	dir := filepath.Join(home, ".kairos-mcp")
	path := filepath.Join(dir, "token")
	if runtime.GOOS != "windows" {
		for name, mode := range map[string]os.FileMode{dir: 0700, path: 0600} {
			if info, err := os.Stat(name); err != nil || info.Mode().Perm() != mode {
				t.Errorf("permissions on %s: %v", name, err)
			}
		}
	}
	if err := os.WriteFile(path, []byte("malformed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := localToken(); err == nil || strings.Contains(err.Error(), "malformed") {
		t.Fatal("did not safely reject invalid token")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	rotated, err := localToken()
	if err != nil || first == rotated {
		t.Fatal("rotation failed")
	}
	if runtime.GOOS == "windows" {
		return
	}
	target := filepath.Join(home, "other")
	if err := os.Rename(path, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := localToken(); err == nil {
		t.Fatal("followed a linked token")
	}
}
