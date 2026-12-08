package convtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"sonara/internal/storage"
)

const (
	All          = "all"
	Topic        = "topic"
	Conversation = "conversation"
)

type Scope struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

var errOutside = errors.New("la consulta está fuera del contexto elegido")

// Queries returns only the tools available in scope. The caller has no Organizer.
func Queries(reader storage.Reader, scope Scope) ([]Tool, error) {
	switch scope.Kind {
	case All, "":
	case Topic:
		topic, err := reader.TopicByIDOrName(scope.ID)
		if err != nil {
			return nil, err
		}
		scope.ID = topic.ID
	case Conversation:
		if scope.ID == "" {
			return nil, errors.New("falta el ID de la conversación")
		}
	default:
		return nil, fmt.Errorf("contexto desconocido: %q", scope.Kind)
	}
	var tools []Tool
	for _, t := range Catalog(Access{Reader: reader}) {
		if t.Kind != Read {
			continue
		}
		if scope.Kind == Conversation && t.Name != "get_conversation" && t.Name != "search_conversations" {
			continue
		}
		run := t.Run
		switch scope.Kind {
		case Topic:
			t.Run = func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				return runInTopic(ctx, reader, scope.ID, t.Name, run, raw)
			}
		case Conversation:
			t.Run = func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if t.Name == "search_conversations" {
					var in searchInput
					if err := json.Unmarshal(raw, &in); err != nil {
						return nil, err
					}
					if in.Topic != "" {
						return nil, errOutside
					}
					items, err := reader.SearchConversation(scope.ID, in.Query, in.Mode, in.Limit)
					if err != nil {
						return nil, err
					}
					return json.Marshal(searchOutput{Results: items})
				}
				var in conversationInput
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, err
				}
				if in.ID != scope.ID {
					return nil, errOutside
				}
				return run(ctx, raw)
			}
		}
		tools = append(tools, t)
	}
	return tools, nil
}

func runInTopic(ctx context.Context, reader storage.Reader, id, name string, run func(context.Context, json.RawMessage) (json.RawMessage, error), raw json.RawMessage) (json.RawMessage, error) {
	switch name {
	case "list_topics":
		topic, err := reader.TopicByIDOrName(id)
		if err != nil {
			return nil, err
		}
		return json.Marshal(topicsOutput{Topics: []storage.Topic{topic}})
	case "get_conversation":
		var in conversationInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		present, err := reader.TopicContains(id, in.ID)
		if err != nil {
			return nil, err
		}
		if !present {
			return nil, errOutside
		}
	case "list_conversations", "search_conversations", "get_topic_context":
		args := make(map[string]json.RawMessage)
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			if args == nil {
				return nil, errors.New("se esperaban argumentos de consulta")
			}
		}
		found := false
		for key, value := range args {
			if !strings.EqualFold(key, "topic") {
				continue
			}
			var requested string
			if err := json.Unmarshal(value, &requested); err != nil {
				return nil, err
			}
			if requested != id && (requested != "" || name == "get_topic_context") {
				topic, err := reader.TopicByIDOrName(requested)
				if err != nil || topic.ID != id {
					return nil, errOutside
				}
			}
			delete(args, key)
			found = true
		}
		if !found && name == "get_topic_context" {
			return nil, errOutside
		}
		args["topic"], _ = json.Marshal(id)
		raw, _ = json.Marshal(args)
	default:
		return nil, errOutside
	}
	return run(ctx, raw)
}
