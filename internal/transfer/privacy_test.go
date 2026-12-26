//go:build unix

package transfer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestImportedArchiveIsPrivate(t *testing.T) {
	c := newComputer(t)
	const name = "2026-01.md"
	history := filepath.Join(c.dir, "history")
	if err := os.Mkdir(history, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(history, name)
	if err := os.WriteFile(file, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := c.setArchive(map[string]string{name: "updated"}); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{history: 0700, file: 0600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s mode %o, want %o", path, info.Mode().Perm(), want)
		}
	}
}
