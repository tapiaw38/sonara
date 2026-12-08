package chatwin

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	backend "sonara/backend/client"
	"sonara/backend/usage"
	"sonara/internal/convtools"
	"sonara/internal/storage"
)

func TestConsultationCannotReadSettingsOrChangeConversations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sonara.db")
	db, err := storage.OpenAt(path)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(err)
	defer db.Close()
	const secret = "private-key-for-consultation-test"
	const privateSetting = "private-setting-for-consultation-test"
	const privateUsage = "private-usage-for-consultation-test"
	must(db.SetSetting(storage.SettingAPIKey, secret))
	must(db.SetSetting("private_test_setting", privateSetting))
	must(db.RecordUsage(usage.Entry{At: time.Now(), Provider: "openai", Function: usage.Copilot, Model: privateUsage, OK: true}))
	must(db.SaveSession("copilot", "interview", "es"))
	must(db.AppendMessage("copilot", "user", "Webhook"))
	must(db.SaveSession("meeting", "meeting", "es"))
	_, err = db.InsertSegment("meeting", storage.TranscriptSegment{Track: storage.TrackOutput, Status: storage.SegmentOK, Text: "Webhook acordado"})
	must(err)
	topic, err := db.CreateTopic("Pagos", "Webhook")
	must(err)
	must(db.SetSessionTopics("meeting", []string{topic.ID}))
	raw, err := sql.Open("sqlite", path)
	must(err)
	defer raw.Close()
	snapshot := func() string {
		t.Helper()
		var b strings.Builder
		for _, table := range []string{"topics", "topic_sessions", "sessions", "messages", "transcript_segments"} {
			rows, err := raw.Query("SELECT * FROM " + table + " ORDER BY rowid")
			must(err)
			columns, err := rows.Columns()
			must(err)
			for rows.Next() {
				data := make([]any, len(columns))
				ptrs := make([]any, len(columns))
				for i := range data {
					ptrs[i] = &data[i]
				}
				must(rows.Scan(ptrs...))
				payload, err := json.Marshal(data)
				must(err)
				fmt.Fprintln(&b, table, string(payload))
			}
			must(rows.Err())
			must(rows.Close())
		}
		return b.String()
	}
	before := snapshot()
	round, results := 0, 0
	a := agent{reader: db.ConversationReader(), provider: fakeConsult(func(_ context.Context, _ string, h []backend.ChatMessage, tools []backend.ToolSpec, _ func(string)) (backend.ChatMessage, error) {
		round++
		for _, msg := range h {
			if msg.Role != "tool" && msg.Role != "system" {
				continue
			}
			for _, sensitive := range []string{secret, privateSetting, privateUsage} {
				if strings.Contains(msg.Content, sensitive) {
					t.Fatalf("%s message exposed non-conversation data", msg.Role)
				}
			}
			if msg.Role == "tool" {
				results++
				if msg.ToolCallID == "search_conversations" && msg.Content != `{"results":[]}` {
					t.Fatalf("private search returned data: %s", msg.Content)
				}
			}
		}
		if round == 1 {
			args := map[string]string{"list_topics": `{}`, "list_conversations": `{}`, "get_conversation": `{"id":"meeting"}`, "get_topic_context": `{"topic":"Pagos"}`, "search_conversations": fmt.Sprintf(`{"query":%q}`, secret)}
			msg := backend.ChatMessage{Role: "assistant"}
			if len(tools) != len(args) {
				t.Fatalf("unexpected tool catalog: %v", tools)
			}
			for _, tool := range tools {
				msg.ToolCalls = append(msg.ToolCalls, backend.ToolCall{ID: tool.Name, Name: tool.Name, Arguments: args[tool.Name]})
			}
			return msg, nil
		}
		return backend.ChatMessage{Role: "assistant", Content: "No encontré ajustes."}, nil
	})}
	_, err = a.ask(t.Context(), "test", convtools.Scope{}, nil, "¿Qué se habló y cuáles son mis ajustes?", nil, nil)
	must(err)
	if round != 2 || results != 5 {
		t.Fatalf("rounds=%d results=%d", round, results)
	}
	if snapshot() != before {
		t.Fatal("consultation changed conversation data")
	}
}
