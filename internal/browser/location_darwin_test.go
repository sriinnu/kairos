package browser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func addACL(t *testing.T, path, entry string) {
	t.Helper()
	if out, err := exec.Command("/bin/chmod", "+a", entry, path).CombinedOutput(); err != nil {
		t.Fatalf("add test ACL: %v: %s", err, out)
	}
	t.Cleanup(func() {
		if out, err := exec.Command("/bin/chmod", "-a", entry, path).CombinedOutput(); err != nil {
			t.Errorf("remove test ACL: %v: %s", err, out)
		}
	})
}

func TestBrowserRejectsUnsafeMacACL(t *testing.T) {
	for _, test := range []struct{ location, rights string }{
		{"ancestor", "delete_child"},
		{"program folder", "add_file"},
		{"program", "write"},
		{"extension", "add_subdirectory"},
		{"extension", "writeattr"},
		{"extension", "read,file_inherit,only_inherit"},
		{"host folder", "delete_child"},
		{"script", "append"},
		{"script", "delete"},
		{"script", "writeextattr"},
		{"script", "writesecurity"},
		{"script", "chown"},
	} {
		t.Run(test.location+"/"+test.rights, func(t *testing.T) {
			exe, ext := browserKit(t)
			dir := filepath.Dir(exe)
			if err := Install(exe, dir); err != nil {
				t.Fatal(err)
			}
			old, err := os.ReadFile(filepath.Join(ext, pairingFile))
			if err != nil {
				t.Fatal(err)
			}
			dirs, err := hostDirs()
			if err != nil {
				t.Fatal(err)
			}
			path := map[string]string{
				"ancestor": filepath.Dir(dir), "program folder": dir,
				"host folder": dirs[len(dirs)-1],
				"program":     exe, "extension": ext, "script": filepath.Join(ext, "background.js"),
			}[test.location]
			addACL(t, path, "group:everyone allow "+test.rights)
			if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0022 != 0 {
				t.Fatal("expected an ACL-only grant")
			}
			if err := Install(exe, "changed"); err == nil || !strings.Contains(err.Error(), "ACL") {
				t.Fatalf("expected ACL rejection, got %v", err)
			}
			if got, err := LoadSettings(); err != nil || got.WorkDir != dir || !paired(string(old)) {
				t.Fatal("failed setup changed the existing registration")
			}
		})
	}
}

func TestBrowserAcceptsReadOnlyMacACL(t *testing.T) {
	exe, ext := browserKit(t)
	addACL(t, filepath.Dir(exe), "group:everyone deny delete")
	addACL(t, filepath.Join(ext, "manifest.json"), "group:everyone allow read,readattr")
	if err := Install(exe, filepath.Dir(exe)); err != nil {
		t.Fatal(err)
	}
}
