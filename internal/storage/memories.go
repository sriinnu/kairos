package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
)

const (
	MaxMemories    = 10_000
	MaxMemoryTags  = 32
	maxMemoryBytes = 32 << 20
)

// Check validates the same UTF-8 byte limits for MCP writes and portable notes.
func (m MemoryRow) Check() error {
	if len(m.Key) == 0 || len(m.Key) > 256 || len(m.Category) > 256 || len(m.Value) > 16<<10 {
		return errors.New("provide a nonempty key, at most 256 bytes each for key and category, and up to 16 KiB for the value")
	}
	if len(m.CreatedAt) > 64 || len(m.UpdatedAt) > 64 {
		return errors.New("assistant note timestamps must be at most 64 bytes")
	}
	var tags []string
	if len(m.Tags) > 2048 || (m.Tags != "" && json.Unmarshal([]byte(m.Tags), &tags) != nil) || len(tags) > MaxMemoryTags {
		return errors.New("assistant notes support up to 32 text tags and 2 KiB of encoded tags")
	}
	for _, tag := range tags {
		if len(tag) > 128 {
			return errors.New("each assistant note tag must be at most 128 bytes")
		}
	}
	return nil
}

func (d *Database) EnsureMemories() error { return d.Exec(createMemoriesTable) }

// SaveMemory checks and writes in the same SQLite transaction, including when
// the CLI and the local MCP server are using separate connections.
func (d *Database) SaveMemory(m MemoryRow, updateOnly bool) (bool, error) {
	if err := m.Check(); err != nil {
		return false, err
	}
	var exists bool
	err := d.inTransaction(func(tx *sql.Tx) error {
		// Take the write lock before reading the remaining quota.
		if _, err := tx.Exec("UPDATE memories SET key=key WHERE 0"); err != nil {
			return err
		}
		var count, total, previous int64
		err := tx.QueryRow(`SELECT count(*), coalesce(sum(size), 0),
            coalesce(max(CASE WHEN key = ? THEN size END), -1)
        FROM (
            SELECT key, octet_length(key) + octet_length(value) +
                coalesce(octet_length(category), 0) + coalesce(octet_length(tags), 0) AS size
            FROM memories
        )`, m.Key).Scan(&count, &total, &previous)
		if err != nil {
			return err
		}
		exists = previous >= 0
		if !exists && updateOnly {
			return nil
		}
		size := int64(len(m.Key) + len(m.Value) + len(m.Category) + len(m.Tags))
		if exists {
			size -= previous
		} else {
			count++
		}
		if size > 0 && count > MaxMemories {
			return errors.New("assistant note limit reached (10,000 notes). Delete old notes before adding more")
		}
		if size > 0 && total+size > maxMemoryBytes {
			return errors.New("assistant notes exceed 32 MiB. Shorten or delete old notes first")
		}
		if exists {
			_, err = tx.Exec("UPDATE memories SET value=?,category=?,tags=?,updated_at=? WHERE key=?", m.Value, m.Category, m.Tags, m.UpdatedAt, m.Key)
		} else {
			_, err = tx.Exec("INSERT INTO memories(key,value,category,tags,created_at,updated_at) VALUES (?,?,?,?,?,?)", m.Key, m.Value, m.Category, m.Tags, m.CreatedAt, m.UpdatedAt)
		}
		return err
	})
	return exists, err
}
