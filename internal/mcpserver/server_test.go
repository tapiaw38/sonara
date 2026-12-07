package mcpserver

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sonara/internal/storage"
)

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
	if err != nil || len(tools.Tools) != 5 {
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
