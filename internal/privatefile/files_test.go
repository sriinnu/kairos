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
