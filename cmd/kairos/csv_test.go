package main

import (
	"bytes"
	"encoding/csv"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
)

func TestCSVSpreadsheetText(t *testing.T) {
	start := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	for _, tc := range []struct{ input, want string }{
		{"=1+1", "'=1+1"}, {"+1", "'+1"}, {"-1", "'-1"}, {"@note", "'@note"},
		{" \t=1", "' \t=1"}, {"\r+1", "'\r+1"}, {"\uFEFF@note", "'\uFEFF@note"},
		{"normal, with \"quotes\"", "normal, with \"quotes\""}, {"one-two", "one-two"}, {"", ""},
	} {
		t.Run(tc.input, func(t *testing.T) {
			sessions := []storage.WorkSession{{Date: start, StartTime: start, EndTime: &end, Note: tc.input, Project: tc.input}}
			leave := []storage.LeaveEntry{{Date: start, Note: tc.input}}
			var buf bytes.Buffer
			if err := exportCSV(&buf, sessions, leave); err != nil {
				t.Fatal(err)
			}
			rows, err := csv.NewReader(&buf).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 3 || rows[1][5] != tc.want || rows[1][8] != tc.want || rows[2][5] != tc.want || rows[1][4] != "1.00" {
				t.Errorf("unexpected export: %q", rows)
			}
			if sessions[0].Note != tc.input || sessions[0].Project != tc.input || leave[0].Note != tc.input {
				t.Fatal("export changed stored text")
			}
		})
	}
}
