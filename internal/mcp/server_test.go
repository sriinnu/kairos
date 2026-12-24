package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kairos/internal/ai"
	"github.com/kairos/internal/config"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
)

func TestPersist(t *testing.T) {
	db, err := storage.New(filepath.Join(t.TempDir(), "test.db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := NewServer(db, tracker.NewWithDefaults(db), nil, 0)
	call := func(args map[string]interface{}) map[string]interface{} {
		t.Helper()
		result, err := server.Hooks["persist"][0](context.Background(), args)
		if err != nil {
			t.Fatal(err)
		}
		return result.(map[string]interface{})
	}

	call(map[string]interface{}{"action": "store", "key": "a", "value": "b", "tags": []interface{}{"x"}})
	got := call(map[string]interface{}{"action": "retrieve", "key": "a"})
	if got["found"] != true || got["value"] != "b" || got["created"].(time.Time).IsZero() {
		t.Errorf("retrieve: %v", got)
	}
	if got := call(map[string]interface{}{"action": "cleanup", "older_than": "2001-01-01"}); got["cleaned"] != true {
		t.Errorf("cleanup: %v", got)
	}
	if got := call(map[string]interface{}{"action": "list"}); got["count"] != 1 {
		t.Errorf("list: %v", got)
	}
	for _, want := range []bool{true, false} {
		if got := call(map[string]interface{}{"action": "delete", "key": "a"}); got["deleted"] != want {
			t.Errorf("delete: %v, want %v", got, want)
		}
	}
	if _, err := server.Hooks["persist"][0](context.Background(), map[string]interface{}{"action": "store"}); err == nil {
		t.Error("store without a key must fail")
	}
}

func TestThinkOfflineDoesNotEchoInput(t *testing.T) {
	db, err := storage.New(filepath.Join(t.TempDir(), "test.db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	t.Setenv("OPENAI_API_KEY", "")
	service := ai.NewAIService(&config.Config{AIProvider: config.ProviderOpenAI})
	server := NewServer(db, tracker.NewWithDefaults(db), service, 0)
	const input = "synthetic-pasted-text"
	result, err := server.Hooks["think"][0](t.Context(), map[string]any{"question": input, "analysis_type": input, "include_history": true})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(result)
	if err != nil || strings.Contains(string(data), input) || !strings.Contains(string(data), "reasoning") {
		t.Fatal("unsafe or missing MCP fallback")
	}
}
