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
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	Category  string    `json:"category"`
	Tags      []string  `json:"tags"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func initMemoriesTable(db *storage.Database) error {
	query := `
	CREATE TABLE IF NOT EXISTS memories (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		key TEXT NOT NULL UNIQUE,
		value TEXT NOT NULL,
		category TEXT,
		tags TEXT,
		created_at TEXT,
		updated_at TEXT
	)`
	return db.Exec(query)
}

// hasMemory reports whether something is stored under a key.
func hasMemory(db *storage.Database, key string) (bool, error) {
	var found bool
	err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM memories WHERE key = ?)", key).Scan(&found)
	return found, err
}

// scanMemory reads the columns key, value, category, tags, created_at, updated_at.
func scanMemory(scan func(...interface{}) error) (Memory, error) {
	var m Memory
	var tags, created, updated string
	if err := scan(&m.Key, &m.Value, &m.Category, &tags, &created, &updated); err != nil {
		return m, err
	}
	json.Unmarshal([]byte(tags), &m.Tags)
	// The database gives them back as text.
	m.CreatedAt, _ = time.Parse(time.RFC3339, created)
	m.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return m, nil
}

func handlePersist(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	if err := initMemoriesTable(db); err != nil {
		return nil, err
	}

	action, _ := args["action"].(string)
	switch action {
	case "store", "retrieve", "delete", "update":
		if key, _ := args["key"].(string); key == "" {
			return nil, fmt.Errorf("%s needs a key", action)
		}
	}

	switch action {
	case "store":
		return persistStore(db, args)
	case "retrieve":
		return persistRetrieve(db, args)
	case "search":
		return persistSearch(db, args)
	case "list":
		return persistList(db, args)
	case "delete":
		return persistDelete(db, args)
	case "update":
		return persistUpdate(db, args)
	case "cleanup":
		return persistCleanup(db, args)
	default:
		return nil, fmt.Errorf("unknown action: %s", action)
	}
}

func persistStore(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	key, _ := args["key"].(string)
	value, _ := args["value"].(string)
	category, _ := args["category"].(string)

	tagsRaw, _ := args["tags"].([]interface{})
	var tags []string
	for _, t := range tagsRaw {
		if s, ok := t.(string); ok {
			tags = append(tags, s)
		}
	}

	tagsJSON, _ := json.Marshal(tags)
	now := time.Now().Format(time.RFC3339)

	// Check if exists
	exists, err := hasMemory(db, key)
	if err != nil {
		return nil, err
	}
	if exists {
		// Update
		if err := db.Exec("UPDATE memories SET value=?, category=?, tags=?, updated_at=? WHERE key=?",
			value, category, string(tagsJSON), now, key); err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"action":     "update",
			"key":        key,
			"updated_at": now,
		}, nil
	}

	// Insert
	if err := db.Exec("INSERT INTO memories (key, value, category, tags, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
		key, value, category, string(tagsJSON), now, now); err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"action":    "store",
		"key":       key,
		"stored_at": now,
		"category":  category,
		"tags":      tags,
	}, nil
}

func persistRetrieve(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	key, _ := args["key"].(string)

	memory, err := scanMemory(db.QueryRow(
		"SELECT key, value, category, tags, created_at, updated_at FROM memories WHERE key = ?", key).Scan)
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

func persistSearch(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	query, _ := args["query"].(string)
	category, _ := args["category"].(string)

	memories, err := getAllMemories(db)
	if err != nil {
		return nil, err
	}

	var results []Memory
	for _, m := range memories {
		// Check query match
		queryMatch := true // default true if no query
		if query != "" {
			queryMatch = false
			queryLower := strings.ToLower(query)
			if strings.Contains(strings.ToLower(m.Key), queryLower) ||
				strings.Contains(strings.ToLower(m.Value), queryLower) {
				queryMatch = true
			}
			for _, tag := range m.Tags {
				if strings.Contains(strings.ToLower(tag), queryLower) {
					queryMatch = true
					break
				}
			}
		}

		// Check category match
		categoryMatch := true // default true if no category
		if category != "" {
			categoryMatch = m.Category == category
		}

		// Both conditions must be true (AND logic)
		if queryMatch && categoryMatch {
			results = append(results, m)
		}
	}

	return map[string]interface{}{
		"count":   len(results),
		"results": results,
	}, nil
}

func persistList(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	category, _ := args["category"].(string)

	memories, err := getAllMemories(db)
	if err != nil {
		return nil, err
	}

	if category != "" {
		var filtered []Memory
		for _, m := range memories {
			if m.Category == category {
				filtered = append(filtered, m)
			}
		}
		memories = filtered
	}

	return map[string]interface{}{
		"count":    len(memories),
		"memories": memories,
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

func persistUpdate(db *storage.Database, args map[string]interface{}) (interface{}, error) {
	key, _ := args["key"].(string)
	value, _ := args["value"].(string)
	category, _ := args["category"].(string)

	tagsRaw, _ := args["tags"].([]interface{})
	var tags []string
	for _, t := range tagsRaw {
		if s, ok := t.(string); ok {
			tags = append(tags, s)
		}
	}

	tagsJSON, _ := json.Marshal(tags)
	now := time.Now().Format(time.RFC3339)

	exists, err := hasMemory(db, key)
	if err != nil {
		return nil, err
	}
	if err := db.Exec("UPDATE memories SET value=?, category=?, tags=?, updated_at=? WHERE key=?",
		value, category, string(tagsJSON), now, key); err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"updated":    exists,
		"key":        key,
		"updated_at": now,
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

func getAllMemories(db *storage.Database) ([]Memory, error) {
	rows, err := db.Query(
		"SELECT key, value, category, tags, created_at, updated_at FROM memories ORDER BY updated_at DESC",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var memories []Memory
	for rows.Next() {
		memory, err := scanMemory(rows.Scan)
		if err != nil {
			return nil, err
		}
		memories = append(memories, memory)
	}

	return memories, rows.Err()
}
