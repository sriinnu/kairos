package tracker

import (
	"testing"

	"github.com/kairos/internal/storage"
)

func TestDeleteSessionByShortID(t *testing.T) {
	tr, db, _ := newLeaveTracker(t)
	session, err := tr.ClockIn("wrong")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveBreak(&storage.Break{SessionID: session.ID, Kind: storage.BreakOther, Start: tr.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.DeleteSession(session.ID[:3]); err == nil {
		t.Error("an ID that is too short must be refused")
	}
	deleted, err := tr.DeleteSession(session.ID[:8])
	if err != nil || deleted.ID != session.ID {
		t.Fatalf("deleted %v, %v", deleted, err)
	}
	if open, err := db.GetActiveSession(); err != nil || open != nil {
		t.Errorf("the session is still there: %v, %v", open, err)
	}
	if breaks, err := db.GetBreaks(session.ID); err != nil || len(breaks) > 0 {
		t.Errorf("its breaks are still there: %v, %v", breaks, err)
	}
	if _, err := tr.DeleteSession(session.ID[:8]); err == nil {
		t.Error("deleting it again must say that it's gone")
	}
}
