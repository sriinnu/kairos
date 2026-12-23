package browser

import (
	"reflect"
	"testing"

	"github.com/kairos/internal/storage"
)

func TestEveryDeletionCanBeUndone(t *testing.T) {
	f := newFixture(t)
	day := "2026-01-14"
	id := f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
	f.at(0, "17:00").do(Request{Action: "stop", ID: id, LunchMinutes: 30})
	f.do(Request{Action: "addBreak", ID: id, Break: Break{Kind: storage.BreakOther, Start: "10:00", End: "10:20"}})
	f.do(Request{Action: "addLeave", Date: "2026-01-15", Leave: NewLeave{Type: "vacation", Until: "2026-01-15", Note: "Skiing"}})
	own := &Holiday{Date: "2026-01-16", Name: "Pongal", Kind: "own", Off: 0.5, Yearly: true}
	f.do(Request{Action: "saveHoliday", Holiday: own})

	handle := func(req Request) Response {
		t.Helper()
		res, err := f.Service.Handle(req)
		if err != nil {
			t.Fatalf("%s: %v", req.Action, err)
		}
		return res
	}
	show := func(date string) Day { return *handle(Request{Action: "day", Date: date}).Day }
	session := show(day).Sessions[0]
	leave := show("2026-01-15").Leave[0]

	for _, c := range []struct {
		date string
		req  Request
	}{
		{day, Request{Action: "deleteBreak", ID: session.Breaks[0].ID}},
		{day, Request{Action: "delete", ID: session.ID}},
		{"2026-01-15", Request{Action: "deleteLeave", ID: leave.ID}},
		{"2026-01-16", Request{Action: "deleteHoliday", Holiday: own}},
	} {
		before := show(c.date)
		res := handle(c.req)
		if res.Deletion == 0 || reflect.DeepEqual(before, show(c.date)) {
			t.Fatalf("%s deleted nothing", c.req.Action)
		}
		handle(Request{Action: "undoDelete", Deletion: res.Deletion})
		if after := show(c.date); !reflect.DeepEqual(before, after) {
			t.Errorf("%s: before %+v, after the undo %+v", c.req.Action, before, after)
		}
		if _, err := f.Service.Handle(Request{Action: "undoDelete", Deletion: res.Deletion}); err == nil {
			t.Errorf("%s was undone twice", c.req.Action)
		}
	}
}

func TestUndoKeepsWhatCameLater(t *testing.T) {
	f := newFixture(t)
	id := f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
	f.at(0, "12:00").do(Request{Action: "stop", ID: id})
	res, err := f.Service.Handle(Request{Action: "delete", ID: id})
	if err != nil {
		t.Fatal(err)
	}
	f.do(Request{Action: "save", Date: "2026-01-14", Session: Session{Start: "09:00", End: "10:00"}})
	if _, err := f.Service.Handle(Request{Action: "undoDelete", Deletion: res.Deletion}); err == nil {
		t.Fatal("two entries at the same time")
	}
	got, err := f.Service.Day("2026-01-14")
	if err != nil || len(got.Sessions) != 1 || got.Sessions[0].Start != "09:00" {
		t.Fatalf("%+v, %v", got, err)
	}
}
