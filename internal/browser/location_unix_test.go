//go:build !windows

package browser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kairos"
)

func browserKit(t *testing.T) (string, string) {
	t.Helper()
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
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(dir, kairos.Extension); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("test"), 0700); err != nil {
		t.Fatal(err)
	}
	return exe, ext
}

func TestRegistrationChecksProgramAndExtensionBeforeWriting(t *testing.T) {
	exe, ext := browserKit(t)
	dir := filepath.Dir(exe)
	parent := filepath.Dir(dir)
	script := filepath.Join(ext, "background.js")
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

func TestOnlyMatchingExtensionCanBePaired(t *testing.T) {
	for _, file := range []string{"background.js", "manifest.json", "other.js", "missing"} {
		t.Run(file, func(t *testing.T) {
			exe, ext := browserKit(t)
			if file == "missing" {
				if err := os.Remove(filepath.Join(ext, "move.js")); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(filepath.Join(ext, file), []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
			if Install(exe, filepath.Dir(exe)) == nil {
				t.Fatal("paired a mismatched extension")
			}
			if _, err := os.Stat(filepath.Join(ext, pairingFile)); !os.IsNotExist(err) {
				t.Fatal("wrote pairing to an unverified folder")
			}
		})
	}
}

func TestPairingRotationAndRevocation(t *testing.T) {
	exe, ext := browserKit(t)
	install := func() string {
		t.Helper()
		if err := Install(exe, filepath.Dir(exe)); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(ext, pairingFile)
		key, err := os.ReadFile(path)
		if err != nil || !paired(string(key)) {
			t.Fatal("installed key not accepted")
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("pairing is not private")
		}
		return string(key)
	}
	old := install()
	current := install()
	if paired(old) {
		t.Fatal("reinstall retained old pairing")
	}
	if err := Uninstall(); err != nil || paired(current) {
		t.Fatal("uninstall did not revoke pairing")
	}
}
