package chatwin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	backend "sonara/backend/client"
	"sonara/internal/convtools"
	"sonara/internal/storage"
)

type fakeConsult func(context.Context, string, []backend.ChatMessage, []backend.ToolSpec, func(string)) (backend.ChatMessage, error)

func (f fakeConsult) Consult(ctx context.Context, provider string, history []backend.ChatMessage, tools []backend.ToolSpec, delta func(string)) (backend.ChatMessage, error) {
	return f(ctx, provider, history, tools, delta)
}

func testDB(t *testing.T) *storage.Store {
	t.Helper()
	db, err := storage.OpenAt(filepath.Join(t.TempDir(), "sonara.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func toolCall(id, name, args string) backend.ChatMessage {
	return backend.ChatMessage{Role: "assistant", ToolCalls: []backend.ToolCall{{ID: id, Name: name, Arguments: args}}}
}

func TestAgentSearchThenRead(t *testing.T) {
	db := testDB(t)
	if err := db.SaveSession("kickoff", "interview", "es"); err != nil {
		t.Fatal(err)
	}
	if err := db.AppendMessage("kickoff", "user", "El webhook reintenta tres veces."); err != nil {
		t.Fatal(err)
	}
	round := 0
	var names []string
	a := agent{reader: db.ConversationReader(), provider: fakeConsult(func(_ context.Context, _ string, msgs []backend.ChatMessage, tools []backend.ToolSpec, delta func(string)) (backend.ChatMessage, error) {
		round++
		if len(tools) != 5 {
			t.Fatalf("unexpected tools: %v", tools)
		}
		switch round {
		case 1:
			return toolCall("a", "search_conversations", `{"query":"webhook"}`), nil
		case 2:
			if !strings.Contains(msgs[len(msgs)-1].Content, `"conversationId":"kickoff"`) {
				t.Fatalf("search: %+v", msgs)
			}
			return toolCall("b", "get_conversation", `{"id":"kickoff","maxChars":19000}`), nil
		default:
			if !strings.Contains(msgs[len(msgs)-1].Content, "El webhook reintenta tres veces.") || !strings.Contains(msgs[len(msgs)-1].Content, `"maxChars":12000`) {
				t.Fatalf("read: %+v", msgs)
			}
			delta("Tres veces [kickoff, turno 0].")
			return backend.ChatMessage{Role: "assistant", Content: "Tres veces [kickoff, turno 0]."}, nil
		}
	})}
	var text string
	result, err := a.ask(t.Context(), "test", convtools.Scope{}, nil, "¿Cuántos reintentos?", func(s string) { text += s }, func(u toolUse) { names = append(names, u.Name) })
	if err != nil || result.Incomplete || round != 3 || text != "Tres veces [kickoff, turno 0]." || strings.Join(names, ",") != "search_conversations,get_conversation" {
		t.Fatalf("result %+v, rounds %d, deltas %q, tools %v, error %v", result, round, text, names, err)
	}
}

func TestAgentLimitAndRefusesWrite(t *testing.T) {
	db := testDB(t)
	calls := 0
	a := agent{reader: db.ConversationReader(), provider: fakeConsult(func(_ context.Context, _ string, h []backend.ChatMessage, tools []backend.ToolSpec, _ func(string)) (backend.ChatMessage, error) {
		calls++
		if calls > 1 && !strings.Contains(h[(calls-1)*2+1].Content, "herramienta no ofrecida") {
			t.Fatalf("expected tool error: %+v", h)
		}
		if calls == 9 {
			if len(tools) != 0 {
				t.Fatal("final request offered tools")
			}
			return backend.ChatMessage{Role: "assistant", Content: "Incompleta."}, nil
		}
		return toolCall(fmt.Sprint(calls), "create_topic", `{"name":"No debe crearse"}`), nil
	})}
	got, err := a.ask(t.Context(), "test", convtools.Scope{}, nil, "Creá un tema", nil, nil)
	topics, listErr := db.Topics()
	if err != nil || listErr != nil || len(topics) != 0 || !got.Incomplete || calls != 9 {
		t.Fatalf("got %+v, calls %d, topics %+v, errors %v %v", got, calls, topics, err, listErr)
	}
}

func TestAgentCancellationStopsRemainingTools(t *testing.T) {
	db := testDB(t)
	calls, executed := 0, 0
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := agent{reader: db.ConversationReader(), provider: fakeConsult(func(_ context.Context, _ string, _ []backend.ChatMessage, _ []backend.ToolSpec, _ func(string)) (backend.ChatMessage, error) {
		calls++
		msg := toolCall("1", "list_topics", `{}`)
		msg.ToolCalls = append(msg.ToolCalls, backend.ToolCall{ID: "2", Name: "list_topics", Arguments: `{}`})
		return msg, nil
	})}
	_, err := a.ask(ctx, "test", convtools.Scope{}, nil, "Listar", nil, func(toolUse) { executed++; cancel() })
	if !errors.Is(err, context.Canceled) || calls != 1 || executed != 1 {
		t.Fatalf("error %v, calls %d, executed %d", err, calls, executed)
	}
}

func TestCompactKeepsMessagesAndToolPairs(t *testing.T) {
	large := strings.Repeat("é", maxHistoryChars/2)
	msgs := []backend.ChatMessage{{Role: "user", Content: "pregunta"}, {Role: "tool", Content: large, ToolCallID: "a"}, {Role: "assistant", Content: "respuesta"}, {Role: "tool", Content: large, ToolCallID: "b"}}
	compact(msgs)
	if msgs[0].Content != "pregunta" || msgs[1].Content != omittedResult || msgs[1].ToolCallID != "a" || msgs[2].Content != "respuesta" || msgs[3].Content != large {
		t.Fatalf("unexpected compaction")
	}
}

// Models ask for tiny pages and then answer from the first turns only; the
// chat always reads with its own budget, never more and never less.
func TestLimitArgsUsesTheChatBudget(t *testing.T) {
	for _, requested := range []string{`{"id":"c","maxChars":1000}`, `{"id":"c","MaxChars":999999}`, `{"id":"c"}`} {
		raw, err := limitArgs("get_conversation", json.RawMessage(requested))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got["maxChars"] != float64(maxResultChars) || len(got) != 2 {
			t.Fatalf("%s -> %s", requested, raw)
		}
	}
}
