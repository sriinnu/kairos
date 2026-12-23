package storage

import (
	"path/filepath"
	"testing"
	"time"
)

func TestFindSessionByStartOfID(t *testing.T) {
	db, err := New(filepath.Join(t.TempDir(), "test.db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	start := time.Date(2026, 1, 14, 8, 0, 0, 0, time.UTC)
	for _, id := range []string{"aaaaaaaa-1111", "aaaaaaaa-2222", "bbbbbbbb-1111"} {
		if err := db.InsertSession(&WorkSession{ID: id, StartTime: start}); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{
		"bbbbbbbb-1111": "bbbbbbbb-1111",
		"bbbbbbbb":      "bbbbbbbb-1111",
		"BBBBBBBB":      "bbbbbbbb-1111",
		"aaaaaaaa-2":    "aaaaaaaa-2222",
		"aaaaaaaa":      "", // two of them
		"bbbbbbbb-1112": "", // a typing mistake must not find another session
		"bbb":           "",
		"":              "",
		"%%%%%%%%":      "",
	} {
		session, err := db.GetSessionByID(id)
		if want == "" {
			if err == nil {
				t.Errorf("%q found %s", id, session.ID)
			}
		} else if err != nil || session.ID != want {
			t.Errorf("%q: got %v, %v; want %s", id, session, err, want)
		}
	}
}
