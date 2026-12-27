package transfer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
)

func TestAssistantNoteLimitsOnTransfer(t *testing.T) {
	source, dest := newComputer(t), newComputer(t)
	c, err := Read(source.export())
	source.must(err)
	c.Hours.Memories = []storage.MemoryRow{{Key: "over", Value: strings.Repeat("x", 16<<10+1)}}
	if err := c.check(); err == nil {
		t.Fatal("accepted oversized note")
	}
	c.Hours.Memories = nil
	for i := range storage.MaxMemories {
		c.Hours.Memories = append(c.Hours.Memories, storage.MemoryRow{Key: fmt.Sprint(i)})
	}
	file, err := c.encode()
	source.must(err)
	dest.must(dest.db.EnsureMemories())
	dest.must(dest.db.Exec("INSERT INTO memories(key,value) VALUES('local','keep')"))
	before := dest.snapshot()
	if _, err := dest.Import(file, Options{Mode: Merge}, nil, now); !errors.Is(err, errTooManyMemories) {
		t.Fatalf("combined quota error: %v", err)
	}
	if !reflect.DeepEqual(before, dest.snapshot()) {
		t.Fatal("rejected merge changed local data")
	}
}

func TestTransferByteLimit(t *testing.T) {
	home := newComputer(t)
	home.work(12, "08:00", "10:00")
	data := home.export()
	path := filepath.Join(t.TempDir(), "copy.kairos")
	exact := append(data, bytes.Repeat([]byte(" "), maxFileBytes-len(data))...)
	home.must(os.WriteFile(path, exact, 0600))
	file, err := ReadFile(path)
	home.must(err)
	office := newComputer(t)
	office.bring(file, Options{Mode: Replace})
	if !reflect.DeepEqual(home.snapshot(), office.snapshot()) {
		t.Fatal("different hours after import at the size limit")
	}
	home.must(os.Truncate(path, maxFileBytes+1))
	if _, err := ReadFile(path); !errors.Is(err, errFileSize) {
		t.Fatalf("file: %v", err)
	}
	if _, err := Read(make([]byte, maxFileBytes+1)); !errors.Is(err, errFileSize) {
		t.Fatalf("in-memory: %v", err)
	}
}

func TestTransferBudgets(t *testing.T) {
	list := "[" + strings.Repeat("0,", maxItems-1) + "0]"
	if err := checkJSON([]byte(list)); err != nil {
		t.Fatal(err)
	}
	over := "[0," + list[1:]
	for name, data := range map[string]string{
		"nested breaks": `{"sessions":[{"breaks":` + over + `}]}`,
		"aggregate":     "[" + strings.Repeat(list+",", maxTotalItems/maxItems) + "0]",
		"note":          `{"note":"` + strings.Repeat("a", maxTextBytes+1) + `"}`,
		"archive":       `{"archive":{"2026-01.md":"` + strings.Repeat("a", maxTextBytes+1) + `"}}`,
		"depth":         strings.Repeat("[", 65) + strings.Repeat("]", 65),
	} {
		if !json.Valid([]byte(data)) || checkJSON([]byte(data)) == nil {
			t.Errorf("%s: expected valid JSON above limit", name)
		}
	}
	home := newComputer(t)
	c, err := Read(home.export())
	home.must(err)
	c.Hours.Preferences = map[string]json.RawMessage{"future": json.RawMessage(`"` + strings.Repeat("a", maxPreferenceBytes) + `"`)}
	if _, err := c.encode(); err == nil {
		t.Fatal("exported oversized preference")
	}
	c.Hours.Preferences = nil
	c.Archive = make(map[string]string)
	for i := range 1201 {
		c.Archive[time.Date(1900, time.January+time.Month(i), 1, 0, 0, 0, 0, time.UTC).Format("2006-01.md")] = ""
	}
	if _, err := c.encode(); err == nil {
		t.Fatal("exported too many months")
	}
}

func TestMergeKeepsUndoWithinLimits(t *testing.T) {
	source, dest := newComputer(t), newComputer(t)
	for i := range 256 {
		source.must(source.db.SetPreference(fmt.Sprintf("setting%d", i), true))
	}
	dest.must(dest.db.SetPreference("local", true))
	before := dest.snapshot()
	file := source.export()
	if _, err := dest.Import(file, Options{Mode: Merge}, nil, now); err == nil || !strings.Contains(err.Error(), "256 preferences") {
		t.Fatalf("merge: %v", err)
	}
	if !reflect.DeepEqual(before, dest.snapshot()) {
		t.Fatal("oversized merge changed the destination")
	}
	dest.bring(file, Options{Mode: Replace})
}

func TestInvalidPreferencesNeverReachStorage(t *testing.T) {
	source := newComputer(t)
	source.work(12, "08:00", "10:00")
	c, err := Read(source.export())
	source.must(err)
	empty, used := newComputer(t), newComputer(t)
	used.work(13, "11:00", "15:00")
	for _, bad := range []struct{ name, value string }{
		{"format", `"wrong"`}, {"format", `{"firstDay":7}`}, {"format", `{"firstDay":-1}`},
		{"country", `{"country":"invalid"}`}, {"country", `[]`},
		{"leave_accounts", `[{"type":"leave-<b>"}]`}, {"leave_accounts", `[{"type":"leave-"}]`},
		{"leave_accounts", `{}`}, {"leave_accounts", `[{"type":"vacation","yearlySeconds":-1}]`},
		{"balance", `{"since":"2026-02-31"}`}, {"balance", `{"seconds":"invalid"}`},
		{"limits", `{"early":-1}`}, {"limits", `null`},
	} {
		t.Run(bad.name, func(t *testing.T) {
			c.Hours.Preferences = map[string]json.RawMessage{bad.name: json.RawMessage(bad.value)}
			file, err := c.encode() // valid checksum, invalid preference
			if err != nil {
				t.Fatal(err)
			}
			for _, dest := range []*computer{empty, used} {
				before := dest.snapshot()
				if _, err := dest.Preview(file, now); err == nil || !strings.Contains(err.Error(), bad.name) {
					t.Fatalf("preview: %v", err)
				}
				for _, o := range []Options{{Mode: Replace}, {Mode: Merge}, {Mode: Merge, Settings: true}} {
					if _, err := dest.Import(file, o, nil, now); err == nil {
						t.Fatalf("accepted with %+v", o)
					}
				}
				if !reflect.DeepEqual(before, dest.snapshot()) || dest.saved != nil {
					t.Fatal("changed the destination")
				}
				if _, err := os.Stat(filepath.Join(dest.dir, "backups")); !os.IsNotExist(err) {
					t.Fatal("wrote an undo copy")
				}
			}
		})
	}
}

func TestTransferPreferencesLoadAfterRestart(t *testing.T) {
	old := work.FirstDay()
	t.Cleanup(func() { work.SetFirstDay(old) })
	source, home := newComputer(t), newComputer(t)
	for k, v := range map[string]string{
		"format": `{"firstDay":5,"hours12":true}`, "country": `{"country":"","region":""}`,
		"balance": `{"since":"2026-01-01","minutes":30}`, "limits": `{"early":15}`,
		"leave_accounts": `[{"type":"vacation","name":"Vacation"}]`, "future": `{"enabled":true}`,
	} {
		source.must(source.db.SetPreference(k, json.RawMessage(v)))
	}
	file := source.export()
	_, err := home.Preview(file, now)
	home.must(err)
	if work.FirstDay() != old {
		t.Fatal("preview changed the week")
	}
	home.bring(file, Options{Mode: Replace})
	tr := tracker.NewWithLocation(home.db, 40, time.UTC)
	tr.SetSchedule(work.EvenSchedule(40))
	home.must(tr.Load(now))
	if tr.Format().FirstDay != time.Friday || string(home.snapshot().Preferences["future"]) != `{"enabled":true}` {
		t.Fatal("lost preferences")
	}
}

func TestTransferLeaveTypes(t *testing.T) {
	source := newComputer(t)
	source.must(source.db.InsertLeave([]storage.LeaveEntry{{Date: now, Type: work.LeaveVacation, Minutes: 60}}))
	c, err := Read(source.export())
	source.must(err)
	c.Hours.Preferences = map[string]json.RawMessage{accountsPreference: json.RawMessage(`[{"type":"leave-café","name":"Old name","removed":true}]`)}
	for _, tc := range []struct {
		id    string
		valid bool
	}{
		{"sick", true}, {"leave-café", true}, {"leave-missing", false},
		{"<b>Day</b>", false}, {"unknown", false}, {"leave-<b>", false},
	} {
		c.Hours.Leave[0].Type = tc.id
		file, err := c.encode()
		source.must(err)
		if _, err := Read(file); (err == nil) != tc.valid {
			t.Errorf("leave type %q, want valid=%t, got error %v", tc.id, tc.valid, err)
		}
	}
}

func TestUntrustedDisplayFieldsAndArchiveMarkup(t *testing.T) {
	source, dest := newComputer(t), newComputer(t)
	source.work(4, "08:00", "10:00")
	dest.work(5, "08:00", "11:00")
	before := dest.snapshot()
	c, err := Read(source.export())
	source.must(err)
	reject := func(name string) {
		t.Helper()
		file, err := c.encode()
		source.must(err)
		if _, err := dest.Preview(file, now); err == nil {
			t.Errorf("preview accepted %s", name)
		}
		if _, err := dest.Import(file, Options{Mode: Replace}, nil, now); err == nil {
			t.Fatalf("import accepted %s", name)
		}
	}
	for _, model := range []*string{&c.Settings.OllamaModel, &c.Settings.OpenAIModel, &c.Settings.ClaudeModel, &c.Settings.GeminiModel} {
		*model = "model\n\u202e"
		reject("model with controls")
		*model = "మోడల్"
	}
	for _, name := range []string{"a\nb", "a\rb", "a\x1b", "a\u009b", "a\u2028", "a\u2029", "a\u2069"} {
		data, err := json.Marshal([]tracker.Account{{Type: work.LeaveVacation, Name: name}})
		source.must(err)
		c.Hours.Preferences = map[string]json.RawMessage{accountsPreference: data}
		reject("leave name with controls")
	}
	c.Hours.Preferences = nil
	for _, text := range []string{"[read](example)", "![icon](example)", "[x]: example", "<b>title</b>"} {
		c.Archive = map[string]string{"2026-01.md": text}
		reject("active archive markup")
	}
	if !reflect.DeepEqual(before, dest.snapshot()) || dest.saved != nil {
		t.Fatal("failed validation modified destination")
	}
	c.Archive = map[string]string{"2026-01.md": "# జనవరి\n| &#91;notes&#93; | A &amp; B |\n"}
	file, err := c.encode()
	source.must(err)
	_, err = dest.Preview(file, now)
	dest.must(err)
}

func TestImportProjectLength(t *testing.T) {
	source, dest := newComputer(t), newComputer(t)
	source.work(4, "08:00", "10:00")
	dest.work(5, "08:00", "11:00")
	before := dest.snapshot()
	c, err := Read(source.export())
	source.must(err)
	valid := strings.Repeat("時", 100)
	for _, name := range []string{valid + "a", strings.Repeat(" ", 101), strings.Repeat("x", maxTextBytes)} {
		c.Hours.Sessions[0].Project = name
		file, err := c.encode()
		source.must(err)
		if _, err := dest.Preview(file, now); err == nil || !strings.Contains(err.Error(), "project") {
			t.Fatalf("preview of %d bytes: %v", len(name), err)
		}
		for _, mode := range []Mode{Merge, Replace} {
			if _, err := dest.Import(file, Options{Mode: mode}, nil, now); err == nil || !strings.Contains(err.Error(), "project") {
				t.Fatalf("%v: %v", mode, err)
			}
		}
		if !reflect.DeepEqual(before, dest.snapshot()) || dest.saved != nil {
			t.Fatal("invalid project changed the destination")
		}
	}
	c.Hours.Sessions[0].Project = valid
	file, err := c.encode()
	source.must(err)
	dest.bring(file, Options{Mode: Replace})
	if dest.snapshot().Sessions[0].Project != valid {
		t.Fatal("100-character name changed")
	}
}
