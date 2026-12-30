//go:build unix

package archive

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateMonthlyArchive(t *testing.T) {
	f := newFixture(t)
	f.add("november", "2026-11-10 08:00", "2026-11-10 16:00")
	f.check(f.ArchiveMonth(2026, time.November, false))
	file := filepath.Join(f.historyPath, "2026-11.md")
	for path, want := range map[string]os.FileMode{f.historyPath: 0700, file: 0600} {
		info, err := os.Stat(path)
		f.check(err)
		if info.Mode().Perm() != want {
			t.Errorf("%s mode %o, want %o", path, info.Mode().Perm(), want)
		}
	}
}
