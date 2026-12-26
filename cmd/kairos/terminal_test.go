package main

import (
	"strings"
	"testing"

	"github.com/kairos/internal/storage"
)

func TestTerminalDisplayEscapesSavedControls(t *testing.T) {
	note := "Plan\n\t\r\x1b\u009b\u202e\u2069\u2028\u2029"
	session := storage.WorkSession{ID: "test\x1b", Note: note, Project: "డెమో 🪴"}
	for _, line := range []string{describeSession(session), noteSuffix(note), describeHoliday(&storage.Holiday{Name: note})} {
		if strings.ContainsAny(line, note[4:]) || !strings.Contains(line, "Plan\\n") || !strings.Contains(line, "\\u202e") {
			t.Errorf("unsafe or lost text in %q", line)
		}
	}
	if !strings.Contains(describeSession(session), session.Project) || session.Label() != session.Project+": "+note {
		t.Fatal("display changed stored data or printable text")
	}
	if shortID("x") != "x" || shortID("0123456789") != "01234567" {
		t.Fatal("short IDs changed")
	}
}
