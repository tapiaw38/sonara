package mcpserver

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sonara/internal/storage"
)

func TestPromptsUseClientWithoutUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sonara.db")
	db, err := storage.OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveSession("one", "meeting", "es"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.InsertSegment("one", storage.TranscriptSegment{Track: storage.TrackMicrophone, Status: storage.SegmentOK, Text: "decisión del equipo"}); err != nil {
		t.Fatal(err)
	}
	topic, err := db.CreateTopic("Tema", "descripción de tema")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetSessionTopics("one", []string{topic.ID}); err != nil {
		t.Fatal(err)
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
	listed, err := client.ListPrompts(ctx, nil)
	if err != nil || len(listed.Prompts) != 4 {
		t.Fatalf("prompts: %+v %v", listed, err)
	}
	for _, tc := range []struct {
		name string
		args map[string]string
		want string
	}{{"summarize_conversation", map[string]string{"id": "one"}, "decisión del equipo"}, {"summarize_topic", map[string]string{"topic": "Tema"}, "descripción de tema"}, {"ask_conversation", map[string]string{"id": "one", "question": "¿qué pasó?"}, "¿qué pasó?"}, {"ask_topic", map[string]string{"topic": "Tema", "question": "¿qué pasó?"}, "decisión del equipo"}} {
		result, err := client.GetPrompt(ctx, &mcp.GetPromptParams{Name: tc.name, Arguments: tc.args})
		if err != nil || len(result.Messages) != 1 {
			t.Fatalf("%s: %+v %v", tc.name, result, err)
		}
		content, ok := result.Messages[0].Content.(*mcp.TextContent)
		if !ok || !strings.Contains(content.Text, tc.want) {
			t.Fatalf("%s: %+v", tc.name, result.Messages)
		}
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var count int
	if err := raw.QueryRow("SELECT COUNT(*) FROM api_usage").Scan(&count); err != nil || count != 0 {
		t.Fatalf("api usage: %d %v", count, err)
	}
}

func TestOrganizationToolsThroughSDK(t *testing.T) {
	db, err := storage.OpenAt(filepath.Join(t.TempDir(), "sonara.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveSession("one", "interview", "es"); err != nil {
		t.Fatal(err)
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
	call := func(name string, args map[string]any, wantError bool) {
		t.Helper()
		res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError != wantError {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
	}
	call("create_topic", map[string]any{"name": "Tema", "description": "contexto"}, false)
	call("create_topic", map[string]any{"name": "tEMA"}, true)
	call("update_topic", map[string]any{"topic": "Tema", "description": "nuevo"}, false)
	call("add_to_topic", map[string]any{"topic": "Tema", "conversationIds": []string{"one", "missing"}}, true)
	topic, err := db.TopicByIDOrName("Tema")
	if err != nil || topic.Conversations != 0 {
		t.Fatalf("partial insert: %+v %v", topic, err)
	}
	call("add_to_topic", map[string]any{"topic": "Tema", "conversationIds": []string{"one", "one"}}, false)
	call("remove_from_topic", map[string]any{"topic": "Tema", "conversationIds": []string{"one"}}, false)
	call("add_to_topic", map[string]any{"topic": "Tema", "conversationIds": []string{"one"}}, false)
	call("rename_conversation", map[string]any{"id": "one", "title": "Nuevo título"}, false)
	call("delete_topic", map[string]any{"topic": "Tema"}, false)
	conversations, err := db.RecentSessions(10)
	if err != nil || len(conversations) != 1 || conversations[0].Title != "Nuevo título" {
		t.Fatalf("deleted conversation: %+v %v", conversations, err)
	}
}

func TestReadToolsMissingDatabase(t *testing.T) {
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	server, err := New(Access{Err: fmt.Errorf("base ausente: abrí Sonara al menos una vez")}).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, name := range []string{"list_topics", "list_conversations", "get_conversation", "search_conversations", "get_topic_context"} {
		args := map[string]any{}
		switch name {
		case "get_conversation":
			args["id"] = "x"
		case "search_conversations":
			args["query"] = "x"
		case "get_topic_context":
			args["topic"] = "x"
		}
		res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		message := ""
		if err == nil && len(res.Content) > 0 {
			if content, ok := res.Content[0].(*mcp.TextContent); ok {
				message = content.Text
			}
		}
		if err != nil || !res.IsError || !strings.Contains(message, "abrí Sonara") {
			t.Fatalf("%s: %+v message=%q %v", name, res, message, err)
		}
	}
}

func TestReadToolsOldDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sonara.db")
	db, err := storage.OpenAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSession("old", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	// Build a real version-7 schema by removing the version-8 tables.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("DROP TABLE topic_sessions; DROP TABLE topics; PRAGMA user_version = 7"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	db, err = storage.OpenExisting(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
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
	for _, test := range []struct {
		name string
		args map[string]any
		fail bool
	}{{"list_conversations", map[string]any{}, false}, {"get_conversation", map[string]any{"id": "old"}, false}, {"search_conversations", map[string]any{"query": "missing"}, false}, {"list_topics", map[string]any{}, true}} {
		res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: test.name, Arguments: test.args})
		if err != nil || res.IsError != test.fail {
			t.Fatalf("%s: %+v %v", test.name, res, err)
		}
	}
}

func TestReadToolsThroughSDK(t *testing.T) {
	db, err := storage.OpenAt(filepath.Join(t.TempDir(), "sonara.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveSession("conversation", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	if err := db.AppendMessage("conversation", "user", "pregunta sobre webhook"); err != nil {
		t.Fatal(err)
	}
	topic, err := db.CreateTopic("Tema", "contexto")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetSessionTopics("conversation", []string{topic.ID}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := New(Access{Reader: db.ConversationReader(), Organizer: db.Organizer()}).Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 11 {
		t.Fatalf("tools: %+v %v", tools, err)
	}
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"list_topics", map[string]any{}},
		{"list_conversations", map[string]any{"topic": "Tema"}},
		{"get_conversation", map[string]any{"id": "conversation"}},
		{"search_conversations", map[string]any{"query": "webhook"}},
		{"get_topic_context", map[string]any{"topic": "Tema"}},
	} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
		if err != nil || result.IsError || len(result.Content) == 0 || result.StructuredContent == nil {
			t.Fatalf("%s: %+v %v", tc.name, result, err)
		}
	}
	for _, tc := range []struct {
		name string
		args map[string]any
	}{{"get_conversation", map[string]any{"id": "missing"}}, {"list_conversations", map[string]any{"topic": "missing"}}} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
		if err != nil || !result.IsError {
			t.Fatalf("missing %s: %+v %v", tc.name, result, err)
		}
	}
}
