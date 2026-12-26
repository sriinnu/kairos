//go:build !windows

package browser

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRegistrationChecksProgramAndExtensionBeforeWriting(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	parent := filepath.Join(home, "downloads")
	dir := filepath.Join(parent, "kairos")
	exe := filepath.Join(dir, "kairos")
	ext := filepath.Join(dir, "extension")
	script := filepath.Join(ext, "js", "main.js")
	if err := os.MkdirAll(filepath.Dir(script), 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{exe, script, filepath.Join(ext, "manifest.json")} {
		if err := os.WriteFile(path, []byte("{}"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := Install(exe, dir); err != nil {
		t.Fatal(err)
	}
	if got, ok := Connected(); !ok || got != exe {
		t.Fatalf("connected to %q", got)
	}
	for _, path := range []string{parent, dir, exe, ext, script} {
		if err := os.Chmod(path, 0775); err != nil {
			t.Fatal(err)
		}
		if err := Install(exe, "changed"); err == nil {
			t.Errorf("accepted shared path %s", path)
		}
		if err := os.Chmod(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{script, ext, exe, parent} {
		if err := os.Rename(path, path+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path+".saved", path); err != nil {
			t.Fatal(err)
		}
		if err := Install(exe, "changed"); err == nil {
			t.Errorf("accepted symlink at %s", path)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".saved", path); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := LoadSettings(); err != nil || got.WorkDir != dir {
		t.Fatal("failed registration replaced saved settings")
	}
}
