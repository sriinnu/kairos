package transfer

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/config"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/work"
)

// Wednesday 14 January 2026.
var now = time.Date(2026, 1, 14, 17, 0, 0, 0, time.UTC)

type computer struct {
	*Kairos
	t     *testing.T
	saved *config.Settings
}

func newComputer(t *testing.T) *computer {
	path := filepath.Join(t.TempDir(), "data.db")
	db, err := storage.New(path, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c := &computer{t: t}
	c.Kairos = New(db, path, config.Settings{Schedule: work.EvenSchedule(40)}, func(s config.Settings) error {
		c.saved = &s
		return nil
	})
	return c
}

func at(day int, hhmm string) time.Time {
	clock, err := time.Parse("15:04", hhmm)
	if err != nil {
		panic(err)
	}
	return time.Date(2026, 1, day, clock.Hour(), clock.Minute(), 0, 0, time.UTC)
}

// work adds a session, running if to is empty, and returns its ID.
func (c *computer) work(day int, from, to string) string {
	c.t.Helper()
	s := &storage.WorkSession{StartTime: at(day, from)}
	if to != "" {
		end := at(day, to)
		s.EndTime = &end
	}
	c.must(c.db.InsertSession(s))
	return s.ID
}

func (c *computer) leave(day int, minutes int) {
	c.t.Helper()
	c.must(c.db.InsertLeave([]storage.LeaveEntry{{Date: at(day, "00:00"), Type: work.LeaveVacation, Minutes: minutes, Note: "Ferien <ü>"}}))
}

func (c *computer) must(err error) {
	c.t.Helper()
	if err != nil {
		c.t.Fatal(err)
	}
}

func (c *computer) export() []byte {
	c.t.Helper()
	file, err := c.Export(json.RawMessage(`{"palette": "ocean", "x": "<b>"}`), now)
	c.must(err)
	return file
}

func (c *computer) bring(file []byte, o Options) *Result {
	c.t.Helper()
	result, err := c.Import(file, o, nil, now)
	c.must(err)
	return result
}

func (c *computer) snapshot() *storage.Snapshot {
	c.t.Helper()
	s, err := c.db.Snapshot()
	c.must(err)
	return s
}

// fill puts something in every table.
func (c *computer) fill() {
	id := c.work(12, "08:00", "16:30")
	end := at(12, "12:30")
	c.must(c.db.SaveBreak(&storage.Break{SessionID: id, Kind: storage.BreakLunch, Start: at(12, "12:00"), End: &end}))
	c.must(c.db.MarkSessionChanged(id, storage.SessionEdited))
	c.must(c.db.SetProject(id, "Client & Co"))
	c.work(14, "08:10", "")
	c.leave(13, 480)
	c.must(c.db.InsertLeave([]storage.LeaveEntry{{Date: at(12, "00:00"), Type: work.LeaveSick, Minutes: 77, Start: "16:30", End: "17:47"}}))
	c.must(c.db.SaveHoliday(&storage.Holiday{Date: at(15, "00:00"), Name: "Sankranti", Kind: work.HolidayOwn, Off: 0.5, Yearly: true}))
	plan := work.EvenSchedule(30)
	c.must(c.db.ReplacePlansFrom(at(5, "00:00"), &plan))
	c.must(c.db.SetPreference("balance", map[string]int{"minutes": 90, "seconds": 7}))
	c.must(c.db.Exec(`CREATE TABLE memories (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE, value TEXT NOT NULL, category TEXT, tags TEXT, created_at TEXT, updated_at TEXT)`))
	c.must(c.db.Exec(`INSERT INTO memories (key, value, category, tags, created_at, updated_at) VALUES ('desk', 'B12', '', 'null', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`))
	c.must(c.setArchive(map[string]string{"2025-12.md": "# December\r\n"}))
}

func TestEverythingArrives(t *testing.T) {
	office, home := newComputer(t), newComputer(t)
	office.fill()
	c := office.snapshot()
	if len(c.Sessions) != 2 || len(c.Leave) != 2 || len(c.Holidays) != 1 || len(c.PastPlans) != 1 || len(c.Memories) != 1 || len(c.Sessions[0].Breaks) != 1 {
		t.Fatalf("the test doesn't cover everything: %+v", c)
	}
	office.settings.Schedule = work.NewSchedule(38.5, 8.25)
	office.must(office.db.SetPreference(backupPreference, "D:\\OneDrive"))
	home.must(home.db.SetPreference(backupPreference, "/Users/me/iCloud"))

	file := office.export()
	if strings.Contains(string(file), "OneDrive") {
		t.Error("the backup folder of this computer is in the file")
	}
	p, err := home.Preview(file, now)
	home.must(err)
	if !p.Empty || p.Recommended != Replace || p.File.Minutes != 510 || p.File.RunningSince == nil || !p.Browser {
		t.Errorf("preview: %+v", p)
	}
	result := home.bring(file, Options{Mode: Replace})

	want, got := office.snapshot(), home.snapshot()
	want.Preferences[backupPreference] = json.RawMessage(`"/Users/me/iCloud"`)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if home.saved == nil || home.saved.Schedule != office.settings.Schedule {
		t.Errorf("settings: %+v", home.saved)
	}
	months, err := home.archive()
	home.must(err)
	if months["2025-12.md"] != "# December\r\n" {
		t.Errorf("archive: %q", months)
	}
	if !strings.Contains(string(result.Browser), "ocean") {
		t.Errorf("browser: %s", result.Browser)
	}

	// Back to nothing.
	if _, err := home.Undo(result.Before, nil, now); err != nil {
		t.Fatal(err)
	}
	if s := home.snapshot(); !isEmpty(s) || string(s.Preferences[backupPreference]) != `"/Users/me/iCloud"` {
		t.Errorf("after undo: %+v", s)
	}
	if months, _ := home.archive(); len(months) != 0 {
		t.Errorf("after undo: %v", months)
	}
}

// Every column has to be in the snapshot. If this fails, add the new one to
// storage/transfer.go and here, and think about older files. What was deleted
// lately can only be undone on the same computer, so it isn't in the file.
func TestSnapshotKnowsAllColumns(t *testing.T) {
	c := newComputer(t)
	c.fill()
	rows, err := c.db.Query(`SELECT m.name || '.' || p.name FROM sqlite_master m, pragma_table_info(m.name) p
		WHERE m.type = 'table' AND m.name NOT LIKE '%_summary' AND m.name NOT LIKE 'sqlite_%' AND m.name <> 'deletions' ORDER BY m.name, p.cid`)
	c.must(err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		c.must(rows.Scan(&name))
		got = append(got, name)
	}
	want := `holidays.date holidays.name holidays.kind holidays.off holidays.yearly
leave_entries.id leave_entries.date leave_entries.type leave_entries.minutes leave_entries.full_day leave_entries.note leave_entries.created_at leave_entries.start_time leave_entries.end_time
memories.id memories.key memories.value memories.category memories.tags memories.created_at memories.updated_at
past_plans.until_date past_plans.plan
preferences.name preferences.value
session_breaks.id session_breaks.session_id session_breaks.kind session_breaks.start_time session_breaks.end_time
session_changes.session_id session_changes.kind session_changes.changed_at
work_sessions.id work_sessions.date work_sessions.start_time work_sessions.end_time work_sessions.break_minutes work_sessions.note work_sessions.project`
	if strings.Join(got, " ") != strings.Join(strings.Fields(want), " ") {
		t.Errorf("got %v", got)
	}
}

func TestRoundTripFinishesTheRunningSession(t *testing.T) {
	office, home := newComputer(t), newComputer(t)
	office.work(13, "08:00", "16:00")
	id := office.work(14, "08:10", "")
	first := office.export()
	home.bring(first, Options{Mode: Replace})

	running, err := home.db.GetActiveSession()
	home.must(err)
	if running == nil || running.ID != id {
		t.Fatalf("running: %+v", running)
	}
	end := at(14, "17:00")
	running.EndTime = &end
	home.must(home.db.UpdateSession(running))
	home.work(15, "09:00", "10:00")

	back := home.export()
	p, err := office.Preview(back, now)
	office.must(err)
	if p.Recommended != Replace || p.Merge.Added != 1 || p.Merge.Updated != 1 || p.Merge.Same != 1 {
		t.Errorf("preview: %+v", p)
	}
	for i := 0; i < 2; i++ { // the second time changes nothing
		office.bring(back, Options{Mode: Merge})
		if got := office.snapshot(); !reflect.DeepEqual(got.Sessions, home.snapshot().Sessions) {
			t.Errorf("sessions: %+v", got.Sessions)
		}
	}

	// The old file must not undo the newer work, and replacing isn't advised.
	p, err = office.Preview(first, now)
	office.must(err)
	if p.Recommended != Merge || p.Merge.Newer != 1 {
		t.Errorf("old file: %+v", p)
	}
	office.bring(first, Options{Mode: Merge})
	if open, _ := office.db.GetActiveSession(); open != nil {
		t.Error("an old file opened the session again")
	}
}

func TestMergeCountsNothingTwice(t *testing.T) {
	office, home := newComputer(t), newComputer(t)
	office.work(12, "08:00", "16:00") // typed in on both
	home.work(12, "08:00", "16:00")
	office.work(13, "08:00", "12:00") // overlaps
	home.work(13, "11:00", "15:00")
	home.work(9, "08:00", "12:00")
	office.leave(7, 480) // the same
	home.leave(7, 480)
	office.leave(8, 480) // different
	home.leave(8, 240)
	office.work(14, "08:00", "") // both running
	home.work(14, "16:00", "")
	office.work(10, "08:00", "09:00")

	result := home.bring(office.export(), Options{Mode: Merge})
	c := result.Changes
	if c.Added != 1 || c.Same != 2 || len(c.Skipped) != 3 || c.OnlyHere != 4 {
		t.Errorf("changes: %+v", c)
	}
	s := home.snapshot()
	if len(s.Sessions) != 5 || len(s.Leave) != 2 {
		t.Errorf("got %d sessions and %d leave", len(s.Sessions), len(s.Leave))
	}
	if home.saved != nil || result.Browser != nil {
		t.Error("the settings changed without being asked for")
	}
	home.bring(office.export(), Options{Mode: Merge, Settings: true})
	if home.saved == nil {
		t.Error("the settings were not taken over")
	}
}

func TestBadFilesChangeNothing(t *testing.T) {
	c := newComputer(t)
	c.fill()
	good := string(c.export())
	before := c.snapshot()
	for name, test := range map[string]struct{ file, want string }{
		"cut off":    {good[:len(good)/2], "damaged"},
		"one letter": {strings.Replace(good, "Sankranti", "Sankrantj", 1), "damaged"},
		"newer":      {strings.Replace(good, `"format":2`, `"format":3`, 1), "newer Kairos"},
		"other":      {`{"name": "x"}`, "not a file from Kairos"},
		"picture":    {"\x89PNG", "not a file from Kairos"},
		"empty":      {"", "not a file from Kairos"},
		"daily copy": {"SQLite format 3\x00", "daily backup"},
	} {
		if _, err := c.Preview([]byte(test.file), now); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: preview says %v", name, err)
		}
		if _, err := c.Import([]byte(test.file), Options{Mode: Replace}, nil, now); err == nil {
			t.Errorf("%s was imported", name)
		}
	}
	if !reflect.DeepEqual(c.snapshot(), before) {
		t.Error("a bad file changed something")
	}
	// Saved again by an editor.
	if _, err := Read([]byte("\ufeff" + good + "\r\n")); err != nil {
		t.Error(err)
	}
}

func TestFailedSettingsLeaveEverything(t *testing.T) {
	office, home := newComputer(t), newComputer(t)
	office.fill()
	home.work(9, "08:00", "12:00")
	before := home.snapshot()
	home.saveSettings = func(config.Settings) error { return errors.New("disk full") }
	if _, err := home.Import(office.export(), Options{Mode: Replace}, nil, now); err == nil {
		t.Fatal("no error")
	}
	if !reflect.DeepEqual(home.snapshot(), before) {
		t.Error("the hours changed")
	}
	if months, _ := home.archive(); len(months) != 0 {
		t.Errorf("the archive changed: %v", months)
	}
	files, _ := os.ReadDir(filepath.Join(home.dir, "backups"))
	if len(files) != 1 {
		t.Errorf("backups: %v", files)
	}
}

func TestTheOnlyRecordOfAMonthStays(t *testing.T) {
	only, copied := removedMark+"4 entries*", "a copy"
	for _, test := range []struct{ here, file, replace, merge string }{
		{only, "", only, only},
		{only, copied, only, only},
		{copied, only, only, only},
		{"mine", copied, copied, "mine"},
	} {
		here, file := map[string]string{"2025-12.md": test.here}, map[string]string{"2025-12.md": test.file}
		if test.file == "" {
			file = nil
		}
		if got := mergeArchive(here, file, Replace)["2025-12.md"]; got != test.replace {
			t.Errorf("replace %+v: got %q", test, got)
		}
		if got := mergeArchive(here, file, Merge)["2025-12.md"]; got != test.merge {
			t.Errorf("merge %+v: got %q", test, got)
		}
	}
}

func TestLeaveKeepsItsAccount(t *testing.T) {
	const (
		shared     = `{"type":"vacation","name":"Vacation","yearlySeconds":1}`
		sharedHere = `{"type":"vacation","name":"Vacation","yearlySeconds":2}`
		fromOffice = `{"type":"leave-freizeitoption","name":"Freizeitoption","later":{"x":[1]}}`
		onlyHere   = `{"type":"leave-care","name":"Care","removed":true}`
	)
	for _, test := range []struct {
		name, here, want string
		options          Options
	}{
		{"merge", "[" + sharedHere + "," + onlyHere + "]", "[" + sharedHere + "," + onlyHere + "," + fromOffice + "]", Options{Mode: Merge}},
		{"merge with settings", "[" + sharedHere + "," + onlyHere + "]", "[" + shared + "," + fromOffice + "," + onlyHere + "]", Options{Mode: Merge, Settings: true}},
		{"merge without accounts here", "", "[" + shared + "," + fromOffice + "]", Options{Mode: Merge}},
		{"replace", "[" + onlyHere + "]", "[" + shared + "," + fromOffice + "]", Options{Mode: Replace}},
	} {
		office, home := newComputer(t), newComputer(t)
		office.must(office.db.SetPreference(accountsPreference, json.RawMessage("["+shared+","+fromOffice+"]")))
		office.must(office.db.InsertLeave([]storage.LeaveEntry{{Date: at(13, "00:00"), Type: "leave-freizeitoption", Minutes: 495}}))
		home.work(9, "08:00", "12:00")
		if test.here != "" {
			home.must(home.db.SetPreference(accountsPreference, json.RawMessage(test.here)))
		}
		home.bring(office.export(), test.options)
		s := home.snapshot()
		if got := string(s.Preferences[accountsPreference]); got != test.want {
			t.Errorf("%s: got  %s\nwant %s", test.name, got, test.want)
		}
		if len(s.Leave) != 1 || s.Leave[0].Type != "leave-freizeitoption" {
			t.Errorf("%s: leave %+v", test.name, s.Leave)
		}
	}
}

// Files from before leave had times say format 1.
func TestReadsOlderFormat(t *testing.T) {
	office := newComputer(t)
	office.leave(13, 120)
	file := string(office.export())
	older := strings.Replace(file, `"format":2`, `"format":1`, 1)
	if older == file {
		t.Fatal("the format is not where it was")
	}
	c, err := Read([]byte(older))
	office.must(err)
	if len(c.Hours.Leave) != 1 || c.Hours.Leave[0].Start != "" {
		t.Errorf("got %+v", c.Hours.Leave)
	}
}

func TestExportExcludesConfiguredAndEnvironmentKeys(t *testing.T) {
	const diskKey = "sentinel-local-config-key"
	const envKey = "sentinel-local-environment-key"
	for _, env := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY"} {
		t.Setenv(env, envKey)
	}
	conf := &config.Config{
		AIProvider: config.ProviderGemini, WeeklyGoal: 40, GeminiModel: "test-model",
		OpenAIAPIKey: diskKey, ClaudeAPIKey: diskKey, GeminiAPIKey: diskKey, CredentialStore: true,
	}
	c := newComputer(t)
	c.settings = conf.Settings()
	file := c.export()
	lower := strings.ToLower(string(file))
	if strings.Contains(string(file), diskKey) || strings.Contains(string(file), envKey) ||
		strings.Contains(lower, "apikey") || strings.Contains(lower, "credentialstore") {
		t.Fatal("transfer export includes credentials or machine-local store configuration")
	}
	content, err := Read(file)
	if err != nil || !reflect.DeepEqual(content.Settings, conf.Settings()) {
		t.Fatal("safe settings export does not round-trip")
	}
	// Even a well-formed file with a valid checksum cannot opt into a
	// machine-specific key store or introduce credential fields.
	var e envelope
	c.must(json.Unmarshal(file, &e))
	const fake = "synthetic-incoming-value"
	injected := strings.Replace(string(e.Data), `"settings":{`, `"settings":{"credentialStore":true,"OpenAIAPIKey":"`+fake+`","ClaudeAPIKey":"`+fake+`","gemini_api_key":"`+fake+`",`, 1)
	if !strings.Contains(injected, fake) {
		t.Fatal("fixture did not include injected fields")
	}
	e.Data = json.RawMessage(injected)
	e.Checksum = checksum(e.Data)
	incoming, err := json.Marshal(e)
	c.must(err)
	for _, mode := range []Mode{Merge, Replace} {
		dest := newComputer(t)
		dest.bring(incoming, Options{Mode: mode, Settings: true})
		if dest.saved == nil || !reflect.DeepEqual(*dest.saved, content.Settings) {
			t.Fatal("import is not confined to portable settings")
		}
		dest.settings = *dest.saved
		if strings.Contains(string(dest.export()), fake) {
			t.Fatal("imported credential re-exported")
		}
	}
}

func TestTransferMemoryMerge(t *testing.T) {
	old, recent := "2026-01-01T10:00:00Z", "2026-01-02T10:00:00Z"
	here := &storage.Snapshot{Memories: []storage.MemoryRow{
		{Key: "alpha", Value: "keep", UpdatedAt: recent}, {Key: "beta", Value: "old", UpdatedAt: old},
	}}
	file := &storage.Snapshot{Memories: []storage.MemoryRow{
		{Key: "beta", Value: "replace", UpdatedAt: recent}, {Key: "alpha", Value: "ignore", UpdatedAt: old},
	}}
	for i := 2; i < maxMemories; i++ {
		file.Memories = append(file.Memories, storage.MemoryRow{Key: strconv.Itoa(i)})
	}
	next, _ := merge(here, file, false, now, time.UTC)
	if len(next.Memories) != maxMemories || next.Memories[0].Value != "keep" || next.Memories[1].Value != "replace" || here.Memories[1].Value != "old" {
		t.Fatal("merge lost changes or mutated the preview source")
	}
	for i := 2; i < maxMemories; i++ {
		if next.Memories[i].Key != strconv.Itoa(i) {
			t.Fatalf("memory out of order at %d", i)
		}
	}
	again, _ := merge(next, file, false, now, time.UTC)
	if !reflect.DeepEqual(next.Memories, again.Memories) {
		t.Fatal("second merge changed memories")
	}
	c := &Contents{Hours: file}
	file.Memories = append(file.Memories, storage.MemoryRow{Key: "over"})
	if !errors.Is(c.check(), errTooManyMemories) {
		t.Fatal("import exceeded limit")
	}
	if _, err := c.encode(); !errors.Is(err, errTooManyMemories) {
		t.Fatal("export exceeded limit")
	}
}
