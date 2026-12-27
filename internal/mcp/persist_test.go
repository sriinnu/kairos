package mcp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/storage"
)

func noteDB(t *testing.T) *storage.Database {
	t.Helper()
	db, err := storage.New(filepath.Join(t.TempDir(), "notes.db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	notes(t, db, "list", nil)
	return db
}

func notes(t *testing.T, db *storage.Database, action string, args map[string]any) map[string]any {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	args["action"] = action
	got, err := handlePersist(db, args)
	if err != nil {
		t.Fatal(action, err)
	}
	return got.(map[string]any)
}

func TestNoteFields(t *testing.T) {
	db := noteDB(t)
	value := strings.Repeat("é", 8192)
	notes(t, db, "store", map[string]any{"key": "a", "value": value})
	for _, action := range []string{"store", "update"} {
		for k, v := range map[string]any{
			"value": value + "a", "category": strings.Repeat("c", 257), "key": strings.Repeat("k", 257),
			"tags": []any{strings.Repeat("t", 129)},
		} {
			args := map[string]any{"action": action, "key": "a"}
			args[k] = v
			if _, err := handlePersist(db, args); err == nil {
				t.Errorf("%s accepted long %s", action, k)
			}
		}
	}
	if notes(t, db, "retrieve", map[string]any{"key": "a"})["value"] != value {
		t.Fatal("failed edit changed note")
	}
}

func TestNotePages(t *testing.T) {
	db := noteDB(t)
	for i := range 103 {
		notes(t, db, "store", map[string]any{"key": fmt.Sprint(i), "category": "demo", "tags": []any{"Ångström"}})
	}
	notes(t, db, "store", map[string]any{"key": "other", "category": "other"})
	for action, field := range map[string]string{"list": "memories", "search": "results"} {
		args := map[string]any{"query": "ÅNG", "category": "demo"}
		first := notes(t, db, action, args)
		if first["count"] != 100 || first["next_offset"] != 100 {
			t.Errorf("%s first page count %v offset %v", action, first["count"], first["next_offset"])
			continue
		}
		args["offset"] = first["next_offset"]
		args["limit"] = float64(3)
		last := notes(t, db, action, args)
		if last["count"] != 3 || last["next_offset"] != nil {
			t.Fatalf("%s last page %v", action, last["count"])
		}
		seen := map[string]bool{}
		for _, p := range []map[string]any{first, last} {
			for _, note := range p[field].([]Memory) {
				if seen[note.Key] || note.Category != "demo" {
					t.Fatal("duplicate or unrelated note")
				}
				seen[note.Key] = true
			}
		}
	}
	for k, v := range map[string]any{"limit": 101, "offset": -1, "query": strings.Repeat("x", 257)} {
		if _, err := handlePersist(db, map[string]any{"action": "search", k: v}); err == nil {
			t.Errorf("accepted invalid %s", k)
		}
	}
}

func TestNotePageBytes(t *testing.T) {
	db := noteDB(t)
	for i := range 4 {
		notes(t, db, "store", map[string]any{"key": fmt.Sprint(i), "value": strings.Repeat("<", 16<<10)})
	}
	for i := range 4 {
		page := notes(t, db, "list", map[string]any{"offset": i})
		data, err := json.Marshal(page)
		if err != nil || len(data) > 128<<10 || page["count"] != 1 {
			t.Fatalf("page %d: %d bytes, count %v", i, len(data), page["count"])
		}
		if i < 3 && page["next_offset"] != i+1 {
			t.Fatal("byte limit lost a row")
		}
	}
}

func TestNoteByteQuota(t *testing.T) {
	db := noteDB(t)
	// Each row is 16 KiB including its four-byte key and two-byte tags.
	// NULs count toward the byte quota even though SQLite length(TEXT) stops there.
	err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<2048)
  INSERT INTO memories(key,value,category,tags)
  SELECT printf('%04d',i),cast(zeroblob(16378) as text),'','[]' FROM n`)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"store", "update"} {
		if _, err := handlePersist(db, map[string]any{"action": action, "key": "0001", "value": strings.Repeat("x", 16379)}); err == nil || !strings.Contains(err.Error(), "32 MiB") {
			t.Fatalf("growth at quota: %v", err)
		}
	}
	if _, err := handlePersist(db, map[string]any{"action": "store", "key": "new"}); err == nil {
		t.Fatal("created note above byte quota")
	}
	notes(t, db, "update", map[string]any{"key": "0001", "value": strings.Repeat("x", 16378)})
	notes(t, db, "store", map[string]any{"key": "0001", "value": "short"})
	notes(t, db, "store", map[string]any{"key": "new"})
}

func TestNoteValidationAndLegacyPage(t *testing.T) {
	db := noteDB(t)
	tags := make([]any, 32)
	for i := range tags {
		tags[i] = "tag"
	}
	notes(t, db, "store", map[string]any{"key": "valid", "tags": tags, "category": strings.Repeat("c", 256)})
	notes(t, db, "delete", map[string]any{"key": "valid"})
	for _, args := range []map[string]any{
		{"action": "store", "key": "note", "tags": append(tags, "extra")},
		{"action": "store", "key": "note", "tags": []any{1}},
		{"action": "store", "key": "note", "tags": []any{strings.Repeat("<", 128), strings.Repeat("<", 128), strings.Repeat("<", 128)}},
		{"action": "store", "key": "note", "value": false},
		{"action": "list", "limit": 0}, {"action": "list", "limit": 1.5}, {"action": "list", "offset": "1"},
	} {
		if _, err := handlePersist(db, args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if err := db.Exec("INSERT INTO memories(key,value) VALUES ('old','needle'),('large',?)", strings.Repeat("x", 130<<10)); err != nil {
		t.Fatal(err)
	}
	page := notes(t, db, "list", map[string]any{"limit": 1})
	stub := page["memories"].([]Memory)[0]
	if !stub.Omitted || stub.Key != "large" || stub.Value != "" || page["next_offset"] != 1 {
		t.Fatal("oversized legacy note stalled pagination")
	}
	args := map[string]any{"query": "needle", "limit": 1}
	page = notes(t, db, "search", args)
	if page["count"] != 0 || page["next_offset"] != 1 {
		t.Fatal("empty page lost continuation")
	}
	args["offset"] = page["next_offset"]
	if notes(t, db, "search", args)["count"] != 1 {
		t.Fatal("search lost later match")
	}
}

func TestNoteCountAndRecovery(t *testing.T) {
	db := noteDB(t)
	if err := db.Exec("WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<9999) INSERT INTO memories(key,value,category,tags,created_at,updated_at) SELECT printf('k%d',i),'longer','','[]','','' FROM n"); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	result := make(chan error, 4)
	for i := range 4 {
		go func() {
			<-start
			_, err := handlePersist(db, map[string]any{"action": "store", "key": fmt.Sprint(i), "value": "test"})
			result <- err
		}()
	}
	close(start)
	successes := 0
	for range 4 {
		if <-result == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("%d writers took the last slot", successes)
	}
	notes(t, db, "store", map[string]any{"key": "k1", "value": "updated"})
	if err := db.Exec("INSERT INTO memories(key,value) VALUES ('legacy','old')"); err != nil {
		t.Fatal(err)
	}
	if _, err := handlePersist(db, map[string]any{"action": "store", "key": "overflow"}); err == nil {
		t.Fatal("grew an over-limit store")
	}
	notes(t, db, "update", map[string]any{"key": "k1", "value": "x"})
	if notes(t, db, "retrieve", map[string]any{"key": "legacy"})["value"] != "old" {
		t.Fatal("legacy note unreadable")
	}
	for _, key := range []string{"legacy", "k2"} {
		notes(t, db, "delete", map[string]any{"key": key})
	}
	notes(t, db, "store", map[string]any{"key": "ok"})
}
