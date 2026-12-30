package privatefile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestFailedStageCleansUp(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "data.db")
	if err := os.WriteFile(dest, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	interrupted := errors.New("source interrupted")
	input := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(interrupted))
	if _, err := Stage(dest, input); !errors.Is(err, interrupted) {
		t.Fatalf("copy error: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected files %v, error %v", entries, err)
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != "existing" {
		t.Fatal("failed copy changed the destination")
	}
}

func TestReportFailurePreservesDestination(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	err := WriteReport(path, func(w io.Writer) error {
		_, _ = io.WriteString(w, "partial")
		return io.ErrShortWrite
	})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "old" {
		t.Fatalf("previous report changed: %q, %v", data, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("temporary files left behind: %v, %v", files, err)
	}
}
