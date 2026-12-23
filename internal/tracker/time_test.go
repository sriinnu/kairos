package tracker

import "testing"

func TestMistypedTimeChangesNothing(t *testing.T) {
	tr, db, _ := newLeaveTracker(t)
	for _, wrong := range []string{"25:99", "8.45", "abc", "0845"} {
		if _, err := tr.ClockInWithTime("", wrong); err == nil {
			t.Errorf("clocked in at %q", wrong)
		}
	}
	if open, err := db.GetActiveSession(); err != nil || open != nil {
		t.Fatalf("a session was started: %v, %v", open, err)
	}

	session, err := tr.ClockInWithTime("", "08:45")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.ClockOutWithTime(session.ID, AutoBreak, "", "99:99"); err == nil {
		t.Error("clocked out at 99:99")
	}
	if err := tr.EditSessionSelective(session.ID, 0, false, "new note", true, "", "24:30"); err == nil {
		t.Error("the end was changed to 24:30")
	}
	if err := tr.EditSessionSelective(session.ID, 0, false, "new note", true, "7:5x", ""); err == nil {
		t.Error("the start was changed to 7:5x")
	}
	after, err := db.GetSessionByID(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.EndTime != nil || after.Note != "" || after.StartTime.Format("15:04") != "08:45" {
		t.Errorf("the session was changed: %+v", after)
	}
}
