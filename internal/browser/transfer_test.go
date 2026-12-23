package browser

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kairos/internal/config"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/transfer"
)

func (f *fixture) withTransfer() *fixture {
	f.SetTransfer(transfer.New(f.db, filepath.Join(f.t.TempDir(), "data.db"), config.Settings{Schedule: f.tracker.Schedule()},
		func(config.Settings) error { return nil }))
	return f
}

func TestLargeExportComesInParts(t *testing.T) {
	office, home := newFixture(t).withTransfer().at(0, "17:00"), newFixture(t).withTransfer().at(0, "17:00")
	for i := 0; i < 1500; i++ {
		end := wednesday.AddDate(0, 0, -i)
		if err := office.db.InsertSession(&storage.WorkSession{
			StartTime: end.Add(-60 * 60e9), EndTime: &end, Note: strings.Repeat("ü<", 300),
		}); err != nil {
			t.Fatal(err)
		}
	}
	var file bytes.Buffer
	for part, parts := 0, 1; part < parts; part++ {
		res, err := office.Handle(Request{Action: "exportAll", Transfer: Transfer{Part: part}})
		if err != nil {
			t.Fatal(err)
		}
		reply, _ := json.Marshal(res)
		if len(reply) > 1000*1000 {
			t.Errorf("part %d is %d bytes, more than the browser takes", part, len(reply))
		}
		file.Write(res.ExportPart.Data)
		if parts = res.ExportPart.Parts; parts < 2 {
			t.Fatal("the test needs more than one part")
		}
	}
	res, err := home.Handle(Request{Action: "importAll", Transfer: Transfer{File: file.String(), Options: transfer.Options{Mode: transfer.Replace}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Moved.Now.Sessions != 1500 {
		t.Errorf("got %d sessions", res.Moved.Now.Sessions)
	}
	if _, err := newFixture(t).withTransfer().Handle(Request{Action: "exportAll", Transfer: Transfer{Part: 1}}); err == nil {
		t.Error("a part without a first one")
	}
}
