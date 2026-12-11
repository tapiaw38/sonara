package chatcompletion_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"sonara/backend/internal/adapters/web/integrations/azureopenai"
	"sonara/backend/internal/adapters/web/integrations/deepseek"
	"sonara/backend/internal/adapters/web/integrations/openai"
	"sonara/backend/internal/adapters/web/integrations/providers"
	"sonara/backend/internal/domain"
	"sonara/backend/internal/platform/config"
)

func TestProviderChatWithTools(t *testing.T) {
	for _, p := range []struct{ name, path, header, auth, model string }{
		{"openai", "/v1/chat/completions", "Authorization", "Bearer local-test", "text-model"},
		{"azure", "/openai/deployments/chat-test/chat/completions?api-version=test-version", "api-key", "local-test", ""},
		{"deepseek", "/v1/chat/completions", "Authorization", "Bearer local-test", "deepseek-chat"},
	} {
		t.Run(p.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RequestURI() != p.path || r.Header.Get(p.header) != p.auth || r.Header.Get("Accept") != "text/event-stream" || r.Method != http.MethodPost {
					t.Errorf("unexpected request: %s %s %v", r.Method, r.URL, r.Header)
				}
				var payload struct {
					Model    string
					Stream   bool
					Tools    []struct{ Function struct{ Name string } }
					Messages []struct{ Role, Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				if !payload.Stream || payload.Model != p.model || len(payload.Tools) != 1 || payload.Tools[0].Function.Name != "search" || len(payload.Messages) != 1 || payload.Messages[0].Role != "user" {
					t.Errorf("unexpected payload: %+v", payload)
				}
				if payload.Messages[0].Content == "fail" {
					http.Error(w, "no", http.StatusTooManyRequests)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Bus","tool_calls":[{"index":1,"id":"b","function":{"name":"get_","arguments":"{\"id\":"}},{"index":0,"id":"a","function":{"name":"sea","arguments":"{\"query\":"}}]}}]}`+"\n\n")
				w.(http.Flusher).Flush()
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"co","tool_calls":[{"index":0,"function":{"name":"rch","arguments":"\"webhook\"}"}},{"index":1,"function":{"name":"conversation","arguments":"\"123\"}"}}]}}]}`+"\n\ndata: [DONE]\n\n")
			}))
			defer srv.Close()
			var chatter providers.ToolChatter
			switch p.name {
			case "openai":
				chatter = openai.NewGateway(config.Config{OpenAIBaseURL: srv.URL + "/v1", OpenAIKey: "local-test", FastModel: p.model})
			case "azure":
				g := azureopenai.NewGateway()
				g.SetConfig(azureopenai.Config{Endpoint: srv.URL, APIKey: "local-test", ChatDeployment: "chat-test", ChatAPIVersion: "test-version"})
				chatter = g
			case "deepseek":
				chatter = deepseek.NewGateway(config.Config{DeepSeekBaseURL: srv.URL + "/v1", DeepSeekKey: "local-test", DeepSeekModelFast: p.model})
			}
			messages := []domain.ChatMessage{{Role: "user", Content: "hola"}}
			tools := []domain.ToolSpec{{Name: "search", Parameters: json.RawMessage(`{"type":"object"}`)}}
			var deltas []string
			got, err := chatter.ChatWithTools(t.Context(), messages, tools, func(text string) { deltas = append(deltas, text) })
			want := domain.ChatMessage{Role: "assistant", Content: "Busco", ToolCalls: []domain.ToolCall{
				{ID: "a", Name: "search", Arguments: `{"query":"webhook"}`},
				{ID: "b", Name: "get_conversation", Arguments: `{"id":"123"}`},
			}}
			if err != nil || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(deltas, []string{"Bus", "co"}) {
				t.Fatalf("got %+v, deltas %v, error %v", got, deltas, err)
			}
			messages[0].Content = "fail"
			_, err = chatter.ChatWithTools(context.Background(), messages, tools, nil)
			if err == nil || !strings.Contains(err.Error(), p.name+": HTTP 429") {
				t.Fatalf("expected named HTTP error, got %v", err)
			}
		})
	}
}
