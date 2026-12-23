package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHoursFolder(t *testing.T) {
	t.Setenv("LocalAppData", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	home, err := Home()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := HoursFolder(); err != nil || got != home {
		t.Fatalf("first = %q, %v", got, err)
	}

	old := t.TempDir()
	if _, ok := FindHours(t.TempDir(), old); ok {
		t.Fatal("found hours in an empty folder")
	}
	if err := os.Mkdir(filepath.Join(old, ".kairos"), 0755); err != nil {
		t.Fatal(err)
	}
	folder, ok := FindHours(filepath.Join(old, "bin"), t.TempDir())
	if !ok || folder != old {
		t.Fatalf("found %q, %v", folder, ok)
	}
	if err := UseHoursIn(folder); err != nil {
		t.Fatal(err)
	}
	if got, err := HoursFolder(); err != nil || got != old {
		t.Fatalf("chosen = %q, %v", got, err)
	}

	// Gone, such as on a disk that isn't connected.
	if err := os.RemoveAll(old); err != nil {
		t.Fatal(err)
	}
	if _, err := HoursFolder(); err == nil {
		t.Fatal("a missing folder was accepted")
	}
}
