// Package convtools defines the conversation operations exposed to assistants.
package convtools

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"sonara/internal/storage"
)

type Access struct {
	Reader    storage.Reader
	Organizer storage.Organizer
	Err       error
}

type Kind int

const (
	Read Kind = iota
	Modify
	Delete
)

type Tool struct {
	Name         string
	Description  string
	Kind         Kind
	InputSchema  *jsonschema.Schema
	OutputSchema *jsonschema.Schema
	Run          func(context.Context, json.RawMessage) (json.RawMessage, error)
}

func schema[T any]() *jsonschema.Schema {
	s, err := jsonschema.ForType(reflect.TypeFor[T](), &jsonschema.ForOptions{})
	if err != nil {
		panic(err)
	}
	return s
}

func define[In, Out any](name, description string, kind Kind, run func(In) (Out, error)) Tool {
	return Tool{
		Name: name, Description: description, Kind: kind,
		InputSchema: schema[In](), OutputSchema: schema[Out](),
		Run: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			var in In
			if len(raw) != 0 {
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, err
				}
			}
			value, err := run(in)
			if err != nil {
				return nil, err
			}
			return json.Marshal(value)
		},
	}
}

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

func Catalog(access Access) []Tool {
	return []Tool{
		define("list_topics", "Listar temas y su actividad", Read, func(in struct{}) (topicsOutput, error) {
			if err := RequireTopics(access); err != nil {
				return topicsOutput{}, err
			}
			topics, err := access.Reader.Topics()
			return topicsOutput{Topics: topics}, err
		}),
		define("list_conversations", "Listar conversaciones guardadas, de la más nueva a la más vieja, filtrando por tema, modo y fechas (since/until en RFC3339).", Read, func(in listInput) (conversationsOutput, error) {
			if access.Err != nil {
				return conversationsOutput{}, access.Err
			}
			if in.Topic != "" {
				if err := RequireTopics(access); err != nil {
					return conversationsOutput{}, err
				}
			}
			items, err := access.Reader.ListConversations(storage.ConversationFilter{Topic: in.Topic, Mode: in.Mode, Since: in.Since, Until: in.Until, Limit: in.Limit})
			return conversationsOutput{Conversations: items}, err
		}),
		define("get_conversation", "Leer una conversación por turnos. maxChars (1000–200000, por defecto 40000) es el tamaño máximo de la respuesta completa; si no entra, truncated=true y se sigue desde nextOffset.", Read, func(in conversationInput) (storage.Conversation, error) {
			if access.Err != nil {
				return storage.Conversation{}, access.Err
			}
			c, err := access.Reader.GetConversation(in.ID, in.Offset, in.MaxChars)
			return c, err
		}),
		define("search_conversations", "Buscar palabras sin distinguir mayúsculas (también con tildes y ñ) en los títulos (field=title) y en lo dicho (field=text, con turnIndex para get_conversation). Coincide si están todas las palabras, en cualquier orden y aunque sean parte de otra (inventario encuentra inventarios). Sin resultados no significa que no se habló del tema. Filtros opcionales por tema y modo.", Read, func(in searchInput) (searchOutput, error) {
			if access.Err != nil {
				return searchOutput{}, access.Err
			}
			if in.Topic != "" {
				if err := RequireTopics(access); err != nil {
					return searchOutput{}, err
				}
			}
			items, err := access.Reader.SearchConversations(in.Query, in.Topic, in.Mode, in.Limit)
			return searchOutput{Results: items}, err
		}),
		define("get_topic_context", "Descripción del tema y sus conversaciones en orden cronológico, en una sola respuesta de como máximo maxChars caracteres. partial lista las que quedaron cortadas (seguir con get_conversation desde nextOffset) y omitted las que no entraron.", Read, func(in struct {
			Topic    string `json:"topic"`
			MaxChars int    `json:"maxChars,omitempty"`
		}) (storage.TopicContext, error) {
			if err := RequireTopics(access); err != nil {
				return storage.TopicContext{}, err
			}
			c, err := access.Reader.GetTopicContext(in.Topic, in.MaxChars)
			return c, err
		}),
		define("create_topic", "Crear un tema", Modify, func(in createTopicInput) (storage.Topic, error) {
			if err := RequireTopics(access); err != nil {
				return storage.Topic{}, err
			}
			t, err := access.Organizer.CreateTopic(in.Name, in.Description)
			return t, err
		}),
		define("update_topic", "Editar un tema", Modify, func(in updateTopicInput) (storage.Topic, error) {
			if err := RequireTopics(access); err != nil {
				return storage.Topic{}, err
			}
			t, err := access.Reader.TopicByIDOrName(in.Topic)
			if err != nil {
				return t, err
			}
			name, desc := t.Name, t.Description
			if in.Name != nil {
				name = *in.Name
			}
			if in.Description != nil {
				desc = *in.Description
			}
			t, err = access.Organizer.UpdateTopic(t.ID, name, desc)
			return t, err
		}),
		define("delete_topic", "Borrar un tema sin borrar conversaciones", Delete, func(in topicInput) (deleteOutput, error) {
			if err := RequireTopics(access); err != nil {
				return deleteOutput{}, err
			}
			t, err := access.Reader.TopicByIDOrName(in.Topic)
			if err != nil {
				return deleteOutput{}, err
			}
			n, err := access.Organizer.DeleteTopic(t.ID)
			return deleteOutput{Deleted: t.Name, ConversationsKept: n}, err
		}),
		define("add_to_topic", "Agregar conversaciones a un tema", Modify, func(in membershipInput) (membershipOutput, error) {
			if err := RequireTopics(access); err != nil {
				return membershipOutput{}, err
			}
			added, already, err := access.Organizer.AddToTopic(in.Topic, in.ConversationIDs)
			return membershipOutput{Added: added, AlreadyThere: already}, err
		}),
		define("remove_from_topic", "Quitar conversaciones de un tema", Modify, func(in membershipInput) (membershipOutput, error) {
			if err := RequireTopics(access); err != nil {
				return membershipOutput{}, err
			}
			removed, notThere, err := access.Organizer.RemoveFromTopic(in.Topic, in.ConversationIDs)
			return membershipOutput{Removed: removed, NotThere: notThere}, err
		}),
		define("rename_conversation", "Renombrar una conversación sin cambiar el contenido", Modify, func(in renameInput) (renameOutput, error) {
			if access.Err != nil {
				return renameOutput{}, access.Err
			}
			if err := RequireTopics(access); err != nil {
				return renameOutput{}, err
			}
			if err := access.Organizer.RenameSession(in.ID, in.Title); err != nil {
				return renameOutput{}, err
			}
			c, err := access.Reader.GetConversation(in.ID, 0, 1)
			if err != nil {
				return renameOutput{}, fmt.Errorf("renombrada, pero no se pudo leer: %w", err)
			}
			return renameOutput{ID: in.ID, Title: c.Title}, nil
		}),
	}
}

func RequireTopics(a Access) error {
	if a.Err != nil {
		return a.Err
	}
	if a.Reader.Version() < 8 {
		return fmt.Errorf("abrí Sonara para actualizar la base de datos antes de usar temas")
	}
	return nil
}
