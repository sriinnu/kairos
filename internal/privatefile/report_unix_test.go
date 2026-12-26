//go:build unix

package privatefile

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestReportRejectsLinksAndSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "original")
	if err := os.WriteFile(original, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"symlink", "hard link", "pipe"} {
		path := filepath.Join(dir, kind)
		var err error
		switch kind {
		case "symlink":
			err = os.Symlink(original, path)
		case "hard link":
			err = os.Link(original, path)
		case "pipe":
			err = syscall.Mkfifo(path, 0600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := Write(path, "new report"); err == nil {
			t.Errorf("accepted %s", kind)
		}
		if data, err := os.ReadFile(original); err != nil || string(data) != "original" {
			t.Fatalf("changed original: %q, %v", data, err)
		}
	}
}
