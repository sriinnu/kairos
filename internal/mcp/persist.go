package mcp

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kairos/internal/storage"
)

// Memory represents a stored memory
type Memory struct {
	ID        int64     `json:"id"`
	Omitted   bool      `json:"omitted,omitempty"`
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	Category  string    `json:"category"`
	Tags      []string  `json:"tags"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// hasMemory reports whether something is stored under a key.
func hasMemory(db *storage.Database, key string) (bool, error) {
	var found bool
	err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM memories WHERE key = ?)", key).Scan(&found)
	return found, err
}

const selectNotes = `SELECT id, key, value, coalesce(category, ''), coalesce(tags, ''),
    coalesce(created_at, ''), coalesce(updated_at, '') FROM memories`

func scanMemory(scan func(...interface{}) error) (Memory, error) {
	var m Memory
	var tags, created, updated string
	if err := scan(&m.ID, &m.Key, &m.Value, &m.Category, &tags, &created, &updated); err != nil {
		return m, err
	}
	json.Unmarshal([]byte(tags), &m.Tags)
	m.CreatedAt, _ = time.Parse(time.RFC3339, created)
	m.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return m, nil
}

func handlePersist(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	if err := db.EnsureMemories(); err != nil {
		return nil, err
	}

	action, _ := args["action"].(string)
	for _, field := range []string{"value", "category", "query"} {
		if raw, present := args[field]; present {
			if _, ok := raw.(string); !ok {
				return nil, fmt.Errorf("%s must be text", field)
			}
		}
	}
	switch action {
	case "store", "retrieve", "delete", "update":
		if key, _ := args["key"].(string); key == "" {
			return nil, fmt.Errorf("%s needs a key", action)
		}
	}

	switch action {
	case "store", "update":
		return persistWrite(db, args, action == "update")
	case "retrieve":
		return persistRetrieve(db, args)
	case "search", "list":
		return persistPage(db, args, action == "search")
	case "delete":
		return persistDelete(db, args)
	case "cleanup":
		return persistCleanup(db, args)
	default:
		return nil, fmt.Errorf("unknown action: %s", action)
	}
}

func persistWrite(db *storage.Database, args map[string]any, updateOnly bool) (any, error) {
	key, _ := args["key"].(string)
	value, _ := args["value"].(string)
	category, _ := args["category"].(string)
	raw, ok := args["tags"].([]any)
	if (!ok && args["tags"] != nil) || len(raw) > storage.MaxMemoryTags {
		return nil, errors.New("use a list of up to 32 text tags")
	}
	for _, x := range raw {
		tag, ok := x.(string)
		if !ok || len(tag) > 128 {
			return nil, errors.New("each tag must be text of at most 128 bytes")
		}
	}
	if raw == nil {
		raw = []any{}
	}
	encoded, _ := json.Marshal(raw)
	now := time.Now().Format(time.RFC3339)
	exists, err := db.SaveMemory(storage.MemoryRow{
		Key: key, Value: value, Category: category, Tags: string(encoded),
		CreatedAt: now, UpdatedAt: now,
	}, updateOnly)
	if err != nil {
		return nil, err
	}
	if updateOnly {
		return map[string]any{"updated": exists, "key": key, "updated_at": now}, nil
	}
	if exists {
		return map[string]any{"action": "update", "key": key, "updated_at": now}, nil
	}
	return map[string]any{"action": "store", "key": key, "stored_at": now, "category": category, "tags": raw}, nil
}

func pageNumber(args map[string]any, name string, fallback, min, max int) (int, error) {
	raw, present := args[name]
	if !present {
		return fallback, nil
	}
	switch v := raw.(type) {
	case int:
		if v >= min && v <= max {
			return v, nil
		}
	case float64:
		if v >= float64(min) && v <= float64(max) && v == float64(int(v)) {
			return int(v), nil
		}
	}
	return 0, fmt.Errorf("%s must be an integer from %d to %d", name, min, max)
}

func (m Memory) matches(q string) bool {
	if q == "" || strings.Contains(strings.ToLower(m.Key), q) || strings.Contains(strings.ToLower(m.Value), q) {
		return true
	}
	for _, tag := range m.Tags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	return false
}

func persistPage(db *storage.Database, args map[string]any, search bool) (any, error) {
	limit, err := pageNumber(args, "limit", 100, 1, 100)
	if err != nil {
		return nil, err
	}
	offset, err := pageNumber(args, "offset", 0, 0, 1<<31-1)
	if err != nil {
		return nil, err
	}
	category, _ := args["category"].(string)
	query, _ := args["query"].(string)
	if len(query) > 256 || len(category) > 256 {
		return nil, errors.New("query and category must each fit in 256 bytes")
	}
	query = strings.ToLower(query)

	// Sort IDs first so SQLite need not sort the note bodies. The extra row
	// distinguishes a full last page from a page with more candidates.
	const pageSQL = selectNotes + ` WHERE id IN (
        SELECT id FROM memories WHERE ? = '' OR category = ?
        ORDER BY updated_at DESC, id DESC LIMIT ? OFFSET ?)
        ORDER BY updated_at DESC, id DESC`
	rows, err := db.Query(pageSQL, category, category, limit+1, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	const pageBytes = 128 << 10
	const overhead = 128 // enclosing object, count and next_offset
	used := overhead
	items := []Memory{}
	out := map[string]any{}
	for scanned := 0; rows.Next(); scanned++ {
		if scanned == limit {
			out["next_offset"] = offset + scanned
			break
		}
		m, err := scanMemory(rows.Scan)
		if err != nil {
			return nil, err
		}
		if search && !m.matches(query) {
			continue
		}
		encoded, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		if len(encoded)+overhead+1 > pageBytes {
			// Older notes can exceed a page. Report a stub and let the cursor advance.
			m = Memory{ID: m.ID, Key: m.Key, Omitted: true}
			if len(m.Key) > 256 {
				m.Key = ""
			}
			encoded, _ = json.Marshal(m)
		}
		used += len(encoded) + 1
		if used > pageBytes {
			out["next_offset"] = offset + scanned
			break
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out["count"] = len(items)
	if search {
		out["results"] = items
	} else {
		out["memories"] = items
	}
	return out, nil
}

func persistRetrieve(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	key, _ := args["key"].(string)

	memory, err := scanMemory(db.QueryRow(
		selectNotes+" WHERE key = ?", key).Scan)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err != nil {
		return map[string]interface{}{
			"found": false,
			"key":   key,
		}, nil
	}

	return map[string]interface{}{
		"found":    true,
		"key":      memory.Key,
		"value":    memory.Value,
		"category": memory.Category,
		"tags":     memory.Tags,
		"created":  memory.CreatedAt,
		"updated":  memory.UpdatedAt,
	}, nil
}

func persistDelete(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	key, _ := args["key"].(string)
	existed, err := hasMemory(db, key)
	if err != nil {
		return nil, err
	}
	if err := db.Exec("DELETE FROM memories WHERE key = ?", key); err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"deleted":    existed,
		"key":        key,
		"deleted_at": time.Now().Format(time.RFC3339),
	}, nil
}

func persistCleanup(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	olderThan, _ := args["older_than"].(string)
	if _, err := time.Parse("2006-01-02", olderThan); err != nil {
		return nil, fmt.Errorf("cleanup needs older_than as YYYY-MM-DD")
	}
	if err := db.Exec("DELETE FROM memories WHERE substr(created_at, 1, 10) < ?", olderThan); err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"cleaned":    true,
		"cleaned_at": time.Now().Format(time.RFC3339),
	}, nil
}
