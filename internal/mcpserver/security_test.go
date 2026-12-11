package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sonara/backend/usage"
	"sonara/internal/storage"
)

func snapshotTable(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	rows, err := db.Query("SELECT * FROM " + table + " ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	result := [][]any{}
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		result = append(result, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestMCPDoesNotExposeKeysOrMutateProtectedTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sonara.db")
	db, err := storage.OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const key = "sk-secret-private-only"
	if err := db.SetSetting(storage.SettingAPIKey, key); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSetting(storage.SettingAudioApp, "test app"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSession("one", "meeting", "es"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.InsertSegment("one", storage.TranscriptSegment{Track: storage.TrackOutput, Status: storage.SegmentOK, Text: "decisión webhook"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSession("two", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	if err := db.AppendMessage("two", "user", "conversación del equipo"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordUsage(usage.Entry{At: time.Now(), Provider: "openai", Function: "test", Model: "test", OK: true}); err != nil {
		t.Fatal(err)
	}
	_, err = db.CreateTopic("Equipo", "contexto")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	tables := []string{"settings", "messages", "transcript_segments", "api_usage"}
	before := map[string]string{}
	for _, table := range tables {
		before[table] = snapshotTable(t, raw, table)
	}
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	server, err := New(Access{Reader: db.ConversationReader(), Organizer: db.Organizer()}).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	tools := []struct {
		name string
		args map[string]any
	}{
		{"list_topics", map[string]any{}}, {"list_conversations", map[string]any{}}, {"get_conversation", map[string]any{"id": "one"}},
		{"search_conversations", map[string]any{"query": key}}, {"get_topic_context", map[string]any{"topic": "Equipo"}},
		{"create_topic", map[string]any{"name": "Temporal"}}, {"update_topic", map[string]any{"topic": "Temporal", "description": "nuevo"}},
		{"add_to_topic", map[string]any{"topic": "Equipo", "conversationIds": []string{"one", "two"}}},
		{"remove_from_topic", map[string]any{"topic": "Equipo", "conversationIds": []string{"two"}}},
		{"rename_conversation", map[string]any{"id": "one", "title": "Reunión"}}, {"delete_topic", map[string]any{"topic": "Temporal"}},
	}
	for _, tool := range tools {
		res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: tool.name, Arguments: tool.args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %+v %v", tool.name, res, err)
		}
		data, _ := json.Marshal(res)
		if strings.Contains(string(data), key) {
			t.Fatalf("key leaked via %s", tool.name)
		}
		if tool.name == "search_conversations" && !strings.Contains(string(data), `"results":[]`) {
			t.Fatalf("search of key returned results: %s", data)
		}
	}
	for _, prompt := range []struct {
		name string
		args map[string]string
	}{{"summarize_conversation", map[string]string{"id": "one"}}, {"summarize_topic", map[string]string{"topic": "Equipo"}}, {"ask_conversation", map[string]string{"id": "one", "question": "¿qué pasó?"}}, {"ask_topic", map[string]string{"topic": "Equipo", "question": "¿qué pasó?"}}} {
		res, err := client.GetPrompt(ctx, &mcp.GetPromptParams{Name: prompt.name, Arguments: prompt.args})
		if err != nil {
			t.Fatalf("%s: %v", prompt.name, err)
		}
		data, _ := json.Marshal(res)
		if strings.Contains(string(data), key) {
			t.Fatalf("key leaked via %s", prompt.name)
		}
	}
	for _, table := range tables {
		if after := snapshotTable(t, raw, table); after != before[table] {
			t.Error(fmt.Sprintf("protected table %s changed: %s -> %s", table, before[table], after))
		}
	}
}
