package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sonara/internal/storage"
)

type topicInput struct {
	Topic string `json:"topic"`
}
type conversationInput struct {
	ID       string `json:"id"`
	Offset   int    `json:"offset,omitempty"`
	MaxChars int    `json:"maxChars,omitempty"`
}
type listInput struct {
	Topic string `json:"topic,omitempty"`
	Mode  string `json:"mode,omitempty"`
	Since string `json:"since,omitempty"`
	Until string `json:"until,omitempty"`
	Limit int    `json:"limit,omitempty"`
}
type searchInput struct {
	Query string `json:"query"`
	Topic string `json:"topic,omitempty"`
	Mode  string `json:"mode,omitempty"`
	Limit int    `json:"limit,omitempty"`
}
type topicsOutput struct {
	Topics []storage.Topic `json:"topics"`
}
type conversationsOutput struct {
	Conversations []storage.SessionSummary `json:"conversations"`
}
type searchOutput struct {
	Results []storage.SearchResult `json:"results"`
}

func New(access Access) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "Sonara", Version: "1.0.0"}, nil)
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	mcp.AddTool(s, &mcp.Tool{Name: "list_topics", Description: "Listar temas y su actividad", Annotations: readonly}, func(ctx context.Context, req *mcp.CallToolRequest, in struct{}) (*mcp.CallToolResult, topicsOutput, error) {
		if err := requireTopics(access); err != nil {
			return nil, topicsOutput{}, err
		}
		topics, err := access.Reader.Topics()
		return nil, topicsOutput{Topics: topics}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "list_conversations", Description: "Listar conversaciones guardadas, de la más nueva a la más vieja, filtrando por tema, modo y fechas (since/until en RFC3339).", Annotations: readonly}, func(ctx context.Context, req *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, conversationsOutput, error) {
		if access.Err != nil {
			return nil, conversationsOutput{}, access.Err
		}
		if in.Topic != "" {
			if err := requireTopics(access); err != nil {
				return nil, conversationsOutput{}, err
			}
		}
		items, err := access.Reader.ListConversations(storage.ConversationFilter{Topic: in.Topic, Mode: in.Mode, Since: in.Since, Until: in.Until, Limit: in.Limit})
		return nil, conversationsOutput{Conversations: items}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "get_conversation", Description: "Leer una conversación por turnos. maxChars (1000–200000, por defecto 40000) es el tamaño máximo de la respuesta completa; si no entra, truncated=true y se sigue desde nextOffset.", Annotations: readonly}, func(ctx context.Context, req *mcp.CallToolRequest, in conversationInput) (*mcp.CallToolResult, storage.Conversation, error) {
		if access.Err != nil {
			return nil, storage.Conversation{}, access.Err
		}
		c, err := access.Reader.GetConversation(in.ID, in.Offset, in.MaxChars)
		return nil, c, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "search_conversations", Description: "Buscar texto sin distinguir mayúsculas (también con tildes y ñ) en los títulos (field=title) y en lo dicho (field=text, con turnIndex para get_conversation). Filtros opcionales por tema y modo.", Annotations: readonly}, func(ctx context.Context, req *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, searchOutput, error) {
		if access.Err != nil {
			return nil, searchOutput{}, access.Err
		}
		if in.Topic != "" {
			if err := requireTopics(access); err != nil {
				return nil, searchOutput{}, err
			}
		}
		items, err := access.Reader.SearchConversations(in.Query, in.Topic, in.Mode, in.Limit)
		return nil, searchOutput{Results: items}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "get_topic_context", Description: "Descripción del tema y sus conversaciones en orden cronológico, en una sola respuesta de como máximo maxChars caracteres. partial lista las que quedaron cortadas (seguir con get_conversation desde nextOffset) y omitted las que no entraron.", Annotations: readonly}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Topic    string `json:"topic"`
		MaxChars int    `json:"maxChars,omitempty"`
	}) (*mcp.CallToolResult, storage.TopicContext, error) {
		if err := requireTopics(access); err != nil {
			return nil, storage.TopicContext{}, err
		}
		c, err := access.Reader.GetTopicContext(in.Topic, in.MaxChars)
		return nil, c, err
	})
	registerOrganization(s, access)
	registerPrompts(s, access)
	return s
}

func requireTopics(a Access) error {
	if a.Err != nil {
		return a.Err
	}
	if a.Reader.Version() < 8 {
		return fmt.Errorf("abrí Sonara para actualizar la base de datos antes de usar temas")
	}
	return nil
}
