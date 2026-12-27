package browser

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
)

// Wednesday 14 January 2026.
var wednesday = time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC)

type fixture struct {
	*Service
	t     *testing.T
	clock time.Time
}

func newFixture(t *testing.T) *fixture {
	db, err := storage.New(filepath.Join(t.TempDir(), "test.db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := &fixture{Service: NewService(db, tracker.NewWithLocation(db, 38.5, time.UTC), time.UTC, func(work.Schedule) error { return nil }), t: t}
	f.now = func() time.Time { return f.clock }
	return f
}

func (f *fixture) at(day int, hhmm string) *fixture {
	f.t.Helper()
	clock, err := timeOn(wednesday.AddDate(0, 0, day), hhmm)
	if err != nil {
		f.t.Fatal(err)
	}
	f.clock = clock
	return f
}

func (f *fixture) add(day int, from, to string, breakMinutes int) {
	f.t.Helper()
	start, _ := timeOn(wednesday.AddDate(0, 0, day), from)
	end, _ := timeOn(wednesday.AddDate(0, 0, day), to)
	if end.Before(start) {
		end = end.AddDate(0, 0, 1)
	}
	if err := f.db.InsertSession(&storage.WorkSession{StartTime: start, EndTime: &end, BreakMinutes: breakMinutes}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) ask(req Request) Response {
	f.t.Helper()
	res, err := f.Handle(req)
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

func (f *fixture) do(req Request) *Status {
	f.t.Helper()
	return f.ask(req).Status
}

func (f *fixture) fails(req Request, want string) {
	f.t.Helper()
	if _, err := f.Handle(req); err == nil || !strings.Contains(err.Error(), want) {
		f.t.Fatalf("got error %v, want one containing %q", err, want)
	}
}

func hours(h float64) int64 { return int64(h * 3600) }

func TestStartAndStopTakesLunchOff(t *testing.T) {
	f := newFixture(t)
	started := f.at(0, "08:00").do(Request{Action: "start"})
	if started.Active == nil || !started.Active.Today || started.Active.LunchMinutes != 30 {
		t.Fatalf("active = %+v", started.Active)
	}
	done := f.at(0, "16:30").do(Request{Action: "stop", ID: started.Active.ID, LunchMinutes: 30})
	if done.Active != nil || done.TodaySeconds != hours(8) || done.WeekSeconds != hours(8) {
		t.Fatalf("status = %+v", done)
	}
}

func TestWeekRunsMondayToSunday(t *testing.T) {
	f := newFixture(t)
	f.add(-3, "09:00", "12:00", 0)  // last Sunday
	f.add(-3, "22:00", "02:00", 0)  // last Sunday, ends on Monday
	f.add(-2, "08:00", "16:30", 30) // Monday
	f.add(0, "08:00", "10:00", 0)   // Wednesday
	status := f.at(0, "11:00").do(Request{Action: "status"})
	if status.TodaySeconds != hours(2) || status.WeekSeconds != hours(10) || status.GoalSeconds != hours(38.5) {
		t.Fatalf("status = %+v", status)
	}
	if sunday := f.at(4, "11:00").do(Request{Action: "status"}); sunday.WeekSeconds != hours(10) {
		t.Fatalf("on Sunday, status = %+v", sunday)
	}
}

func TestLunchIsNotTakenOffTwice(t *testing.T) {
	for name, tc := range map[string]struct {
		day, breakMinutes int
		end, restart      string
		want              int
	}{
		"already recorded": {0, 30, "12:00", "12:05", 0},
		"long pause":       {0, 0, "12:00", "12:45", 0},
		"short pause":      {0, 0, "12:00", "12:10", 30},
		"Friday":           {2, 0, "12:00", "12:00", 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.add(tc.day, "08:00", tc.end, tc.breakMinutes)
			got := f.at(tc.day, tc.restart).do(Request{Action: "start"}).Active.LunchMinutes
			if got != tc.want {
				t.Fatalf("lunch = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestShortSessionNeverGoesNegative(t *testing.T) {
	f := newFixture(t)
	id := f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
	done := f.at(0, "08:10").do(Request{Action: "stop", ID: id, LunchMinutes: 30})
	if done.TodaySeconds != 600 {
		t.Fatalf("today = %d", done.TodaySeconds)
	}
}

func TestForgottenSession(t *testing.T) {
	f := newFixture(t)
	id := f.at(-1, "08:00").do(Request{Action: "start"}).Active.ID
	next := f.at(0, "09:00").do(Request{Action: "status"})
	if next.Active == nil || next.Active.Today {
		t.Fatalf("active = %+v", next.Active)
	}
	f.fails(Request{Action: "start"}, "already running")
	done := f.do(Request{Action: "stop", ID: id, At: "16:30", LunchMinutes: 30})
	if done.TodaySeconds != 0 || done.WeekSeconds != hours(8) {
		t.Fatalf("status = %+v", done)
	}
}

func TestStartEarlier(t *testing.T) {
	f := newFixture(t)
	f.add(0, "06:00", "07:00", 0)
	f.at(0, "09:00")
	f.fails(Request{Action: "start", At: "06:30"}, "overlaps")
	f.fails(Request{Action: "start", At: "10:00"}, "still to come")
	f.fails(Request{Action: "start", At: "nonsense"}, "not a time")
	start := f.do(Request{Action: "start", At: "08:15"}).Active.Start
	if start.Format("15:04") != "08:15" {
		t.Fatalf("start = %v", start)
	}
}

func TestStopRejectsBadInput(t *testing.T) {
	f := newFixture(t)
	id := f.at(0, "08:00").do(Request{Action: "start"}).Active.ID
	f.at(0, "12:00")
	f.fails(Request{Action: "stop", ID: "other"}, "no longer running")
	f.fails(Request{Action: "stop", ID: id, At: "13:00"}, "still to come")
	if f.do(Request{Action: "status"}).Active == nil {
		t.Fatal("a rejected stop ended the session")
	}
}

func testPairing(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, home)
	}
	dir, err := dataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := pair(dir, home); err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(home, pairingFile))
	if err != nil {
		t.Fatal(err)
	}
	return string(key)
}

func TestNativeRequestsRequirePairingBeforeDispatch(t *testing.T) {
	key := testPairing(t)
	var in, out bytes.Buffer
	frames := []struct {
		body  string
		allow bool
	}{
		{fmt.Sprintf(`{"action":"status","clientVersion":%q,"extension":%q}`, Version, ExtensionID), false},
		{fmt.Sprintf(`{"action":"start","clientVersion":%q,"pairToken":%q}`, Version, strings.Repeat("x", 64)), false},
		{fmt.Sprintf(`{"action":"status","clientVersion":"0.12.2","pairToken":%q}`, key), false},
		{fmt.Sprintf(`{"action":"exportAll","clientVersion":%q,"pairToken":%q}`, Version, key), true},
		{`{"action":"exportAll","transfer":{"part":1}}`, false},
	}
	for _, frame := range frames {
		binary.Write(&in, binary.LittleEndian, uint32(len(frame.body)))
		in.WriteString(frame.body)
	}
	calls := 0
	if err := Serve(&in, &out, func(req Request) (Response, error) {
		calls++
		if req.Action != "exportAll" || calls != 1 {
			t.Fatal("unpaired request reached the service")
		}
		return Response{Status: &Status{}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || bytes.Contains(out.Bytes(), []byte(key)) {
		t.Fatal("valid request was dropped or pairing was disclosed")
	}
	for i, frame := range frames {
		var reply Response
		size := binary.LittleEndian.Uint32(out.Next(4))
		if err := json.Unmarshal(out.Next(int(size)), &reply); err != nil {
			t.Fatal(err)
		}
		if (reply.Status != nil) != frame.allow || (!frame.allow && !strings.Contains(reply.Error, "browser install")) {
			t.Fatalf("unexpected reply at frame %d", i)
		}
	}
}

func TestServeFraming(t *testing.T) {
	f := newFixture(t)
	f.at(0, "08:00")
	auth := fmt.Sprintf(`"clientVersion":%q,"pairToken":%q`, Version, testPairing(t))
	var in, out bytes.Buffer
	for _, body := range []string{`{"action":"start",` + auth + "}", `not json`, `{"action":"nope",` + auth + "}"} {
		binary.Write(&in, binary.LittleEndian, uint32(len(body)))
		in.WriteString(body)
	}
	if err := Serve(&in, &out, f.Handle); err != nil {
		t.Fatal(err)
	}
	var got []Response
	for out.Len() > 0 {
		var res Response
		size := binary.LittleEndian.Uint32(out.Next(4))
		if err := json.Unmarshal(out.Next(int(size)), &res); err != nil {
			t.Fatal(err)
		}
		got = append(got, res)
	}
	if len(got) != 3 || got[0].Status.Active == nil || got[1].Error == "" || got[2].Error == "" {
		t.Fatalf("responses = %+v", got)
	}
}

func TestExtensionIDMatchesManifest(t *testing.T) {
	data, err := os.ReadFile("../../extension/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct{ Key, Version string }
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Version != Version {
		t.Fatalf("manifest has version %s, install.go has %s", manifest.Version, Version)
	}
	key, err := base64.StdEncoding.DecodeString(manifest.Key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(key)
	id := ""
	for _, b := range sum[:16] {
		id += string(rune('a'+b>>4)) + string(rune('a'+b&15))
	}
	if id != ExtensionID {
		t.Fatalf("manifest gives %s, code has %s", id, ExtensionID)
	}
}

func TestStatusRecoversLegacyLongProject(t *testing.T) {
	f := newFixture(t).at(0, "08:00")
	id := f.do(Request{Action: "start", Project: "Example"}).Active.ID
	name := strings.Repeat("x", maxReplyBytes)
	if err := f.db.SetProject(id, name); err != nil {
		t.Fatal(err)
	}
	status := f.do(Request{Action: "status"})
	if len(status.Projects) != 0 || status.Active == nil || status.Active.ID != id || status.Active.Project != "" {
		t.Fatal("oversized project blocked active session status")
	}
	saved, err := f.db.GetActiveSession()
	if err != nil || saved.Project != name {
		t.Fatal("display changed stored data")
	}
}

func TestServeBoundsEncodedReplies(t *testing.T) {
	var in, out bytes.Buffer
	body := fmt.Sprintf(`{"clientVersion":%q,"pairToken":%q}`, Version, testPairing(t))
	for range 3 {
		in.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(body))))
		in.WriteString(body)
	}
	projects := make([]string, 2500)
	for i := range projects {
		projects[i] = fmt.Sprintf("%04d%s", i, strings.Repeat("&", 96))
	}
	step := 0
	err := Serve(&in, &out, func(Request) (Response, error) {
		step++
		switch step {
		case 1:
			return Response{Status: &Status{Projects: projects, TodaySeconds: 42}}, nil
		case 2:
			return Response{Error: strings.Repeat("x", maxReplyBytes)}, nil
		default:
			return Response{Status: &Status{TodaySeconds: 23}}, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		var n uint32
		if err := binary.Read(&out, binary.LittleEndian, &n); err != nil || n > maxReplyBytes {
			t.Fatalf("frame %d: size %d, %v", i, n, err)
		}
		var reply Response
		if err := json.Unmarshal(out.Next(int(n)), &reply); err != nil || reply.Version != Version {
			t.Fatalf("frame %d: %v", i, err)
		}
		switch i {
		case 0:
			if reply.Status == nil || reply.Status.TodaySeconds != 42 || len(reply.Status.Projects) == 0 || reply.Status.Projects[0] != projects[0] {
				t.Fatal("recent project or totals lost")
			}
		case 1:
			if reply.Error == "" {
				t.Fatal("missing error for oversized response")
			}
		case 2:
			if reply.Status == nil || reply.Status.TodaySeconds != 23 {
				t.Fatal("host did not recover")
			}
		}
	}
}
