package ai

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kairos/internal/storage"
)

func TestAnalysisBoundsArchiveText(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.New(filepath.Join(dir, "db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := NewDataQuerierWithHistory(db, nil, dir)
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"2026-01.md", "2026-02.md", "2026-03.md"} {
		write(name, "# "+strings.Repeat("x", (1<<20)-2))
	}
	check := func() string {
		t.Helper()
		got, err := q.BuildDataContext()
		if err != nil {
			t.Fatal(err)
		}
		if len(got) > 8192 || !utf8.ValidString(got) || strings.Contains(got, "xxxx") || strings.Contains(got, "デモ") || !strings.Contains(got, "CURRENT WORK DATA") {
			t.Fatalf("unexpected context, %d bytes", len(got))
		}
		return got
	}
	check()
	write("2026-01.md", strings.Repeat("# デモ\n| Total Hours | 3.25 |\n", 20000))
	write("2026-02.md", "| Total Hours | NaN |\n")
	write("2026-03.md", "| Total Hours | 56.75 |\n")
	got := check()
	if strings.Count(got, "January 2026: 3.25 hours") != 1 || !strings.Contains(got, "March 2026: 56.75 hours") || strings.Contains(got, "NaN") {
		t.Fatal("expected exactly one numeric total per valid month")
	}
}
