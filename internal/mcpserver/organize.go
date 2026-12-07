package mcpserver

import (
	"context"
	"fmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sonara/internal/storage"
)

type createTopicInput struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}
type updateTopicInput struct {
	Topic       string  `json:"topic"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}
type membershipInput struct {
	Topic           string   `json:"topic"`
	ConversationIDs []string `json:"conversationIds"`
}
type deleteOutput struct {
	Deleted           string `json:"deleted"`
	ConversationsKept int    `json:"conversationsKept"`
}
type membershipOutput struct {
	Added        int `json:"added,omitempty"`
	AlreadyThere int `json:"alreadyThere,omitempty"`
	Removed      int `json:"removed,omitempty"`
	NotThere     int `json:"notThere,omitempty"`
}
type renameInput struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
type renameOutput struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func registerOrganization(s *mcp.Server, access Access) {
	falseHint := false
	trueHint := true
	modify := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: &falseHint, IdempotentHint: true}
	deleteHint := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: &trueHint, IdempotentHint: true}
	check := func() error { return requireTopics(access) }
	mcp.AddTool(s, &mcp.Tool{Name: "create_topic", Description: "Crear un tema", Annotations: modify}, func(_ context.Context, _ *mcp.CallToolRequest, in createTopicInput) (*mcp.CallToolResult, storage.Topic, error) {
		if err := check(); err != nil {
			return nil, storage.Topic{}, err
		}
		t, err := access.Organizer.CreateTopic(in.Name, in.Description)
		return nil, t, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "update_topic", Description: "Editar un tema", Annotations: modify}, func(_ context.Context, _ *mcp.CallToolRequest, in updateTopicInput) (*mcp.CallToolResult, storage.Topic, error) {
		if err := check(); err != nil {
			return nil, storage.Topic{}, err
		}
		t, err := access.Reader.TopicByIDOrName(in.Topic)
		if err != nil {
			return nil, t, err
		}
		name, desc := t.Name, t.Description
		if in.Name != nil {
			name = *in.Name
		}
		if in.Description != nil {
			desc = *in.Description
		}
		t, err = access.Organizer.UpdateTopic(t.ID, name, desc)
		return nil, t, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "delete_topic", Description: "Borrar un tema sin borrar conversaciones", Annotations: deleteHint}, func(_ context.Context, _ *mcp.CallToolRequest, in topicInput) (*mcp.CallToolResult, deleteOutput, error) {
		if err := check(); err != nil {
			return nil, deleteOutput{}, err
		}
		t, err := access.Reader.TopicByIDOrName(in.Topic)
		if err != nil {
			return nil, deleteOutput{}, err
		}
		n, err := access.Organizer.DeleteTopic(t.ID)
		return nil, deleteOutput{Deleted: t.Name, ConversationsKept: n}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "add_to_topic", Description: "Agregar conversaciones a un tema", Annotations: modify}, func(_ context.Context, _ *mcp.CallToolRequest, in membershipInput) (*mcp.CallToolResult, membershipOutput, error) {
		if err := check(); err != nil {
			return nil, membershipOutput{}, err
		}
		added, already, err := access.Organizer.AddToTopic(in.Topic, in.ConversationIDs)
		return nil, membershipOutput{Added: added, AlreadyThere: already}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "remove_from_topic", Description: "Quitar conversaciones de un tema", Annotations: modify}, func(_ context.Context, _ *mcp.CallToolRequest, in membershipInput) (*mcp.CallToolResult, membershipOutput, error) {
		if err := check(); err != nil {
			return nil, membershipOutput{}, err
		}
		removed, notThere, err := access.Organizer.RemoveFromTopic(in.Topic, in.ConversationIDs)
		return nil, membershipOutput{Removed: removed, NotThere: notThere}, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "rename_conversation", Description: "Renombrar una conversación sin cambiar el contenido", Annotations: modify}, func(_ context.Context, _ *mcp.CallToolRequest, in renameInput) (*mcp.CallToolResult, renameOutput, error) {
		if access.Err != nil {
			return nil, renameOutput{}, access.Err
		}
		if err := check(); err != nil {
			return nil, renameOutput{}, err
		}
		if err := access.Organizer.RenameSession(in.ID, in.Title); err != nil {
			return nil, renameOutput{}, err
		}
		c, err := access.Reader.GetConversation(in.ID, 0, 1)
		if err != nil {
			return nil, renameOutput{}, fmt.Errorf("renombrada, pero no se pudo leer: %w", err)
		}
		return nil, renameOutput{ID: in.ID, Title: c.Title}, nil
	})
}
