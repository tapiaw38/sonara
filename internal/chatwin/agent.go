package chatwin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	backend "sonara/backend/client"
	"sonara/internal/convtools"
	"sonara/internal/storage"
)

const (
	maxRounds       = 8
	maxResultChars  = 12000
	maxHistoryChars = 120000
)

const omittedResult = `{"omitted":true}`

type consultant interface {
	Consult(context.Context, string, []backend.ChatMessage, []backend.ToolSpec, func(string)) (backend.ChatMessage, error)
}

type agent struct {
	provider consultant
	reader   storage.Reader
}

type toolUse struct {
	Name      string
	Arguments json.RawMessage
	Result    json.RawMessage
}

type answer struct {
	History    []backend.ChatMessage
	Incomplete bool
}

// ask is synchronous and owns its copy of the message history. Cancelling ctx
// stops the request and prevents more tools or requests for this question.
func (a agent) ask(ctx context.Context, provider string, scope convtools.Scope, history []backend.ChatMessage, question string, delta func(string), used func(toolUse)) (answer, error) {
	tools, err := convtools.Queries(a.reader, scope)
	if err != nil {
		return answer{}, err
	}
	byName := make(map[string]convtools.Tool, len(tools))
	specs := make([]backend.ToolSpec, 0, len(tools))
	for _, tool := range tools {
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			return answer{}, err
		}
		byName[tool.Name] = tool
		specs = append(specs, backend.ToolSpec{Name: tool.Name, Description: tool.Description, Parameters: schema})
	}
	if len(history) == 0 {
		prompt, err := systemPrompt(a.reader, scope)
		if err != nil {
			return answer{}, err
		}
		history = []backend.ChatMessage{{Role: "system", Content: prompt}}
	}
	result := answer{History: append(slices.Clone(history), backend.ChatMessage{Role: "user", Content: question})}
	for round := 0; ; round++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		compact(result.History)
		request := result.History
		offer := specs
		if round == maxRounds {
			result.Incomplete = true
			offer = nil
			request = append(slices.Clone(request), backend.ChatMessage{Role: "system", Content: "Terminá ahora con la información disponible. Aclará en el idioma del usuario que la respuesta quedó incompleta porque se alcanzó el límite de consultas."})
		}
		msg, err := a.provider.Consult(ctx, provider, request, offer, delta)
		if err != nil {
			return result, err
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if round == maxRounds && len(msg.ToolCalls) != 0 {
			if msg.Content == "" {
				return result, fmt.Errorf("el proveedor %q no devolvió una respuesta final", provider)
			}
			msg.ToolCalls = nil
		}
		result.History = append(result.History, msg)
		if len(msg.ToolCalls) == 0 {
			return result, nil
		}
		for _, call := range msg.ToolCalls {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			tool, allowed := byName[call.Name]
			args := json.RawMessage(call.Arguments)
			var payload json.RawMessage
			var toolErr error
			if allowed {
				args, toolErr = limitArgs(call.Name, args)
				if toolErr == nil {
					payload, toolErr = tool.Run(ctx, args)
				}
				if err := ctx.Err(); err != nil {
					return result, err
				}
			} else {
				toolErr = fmt.Errorf("herramienta no ofrecida; la consulta sólo puede leer")
			}
			if toolErr != nil {
				payload, _ = json.Marshal(map[string]string{"error": toolErr.Error()})
			}
			if utf8.RuneCount(payload) > maxResultChars {
				payload = reduceResult(payload)
			}
			if allowed && toolErr == nil && used != nil {
				used(toolUse{Name: call.Name, Arguments: args, Result: payload})
			}
			result.History = append(result.History, backend.ChatMessage{Role: "tool", ToolCallID: call.ID, Content: string(payload)})
		}
	}
}

func limitArgs(name string, raw json.RawMessage) (json.RawMessage, error) {
	args := map[string]json.RawMessage{}
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
	}
	if args == nil {
		return nil, fmt.Errorf("se esperaban argumentos de consulta")
	}
	if name == "get_conversation" || name == "get_topic_context" {
		maxChars := maxResultChars
		// Decode via the same case-insensitive field matching as the tool.
		var requested struct{ MaxChars int }
		if len(raw) != 0 {
			if err := json.Unmarshal(raw, &requested); err != nil {
				return nil, err
			}
		}
		if requested.MaxChars > 0 {
			maxChars = min(maxChars, requested.MaxChars)
		}
		for key := range args {
			if strings.EqualFold(key, "maxChars") {
				delete(args, key)
			}
		}
		args["maxChars"], _ = json.Marshal(maxChars)
	}
	return json.Marshal(args)
}

// Keep results as valid JSON, keeping the first matches for oversized lists.
func reduceResult(raw json.RawMessage) json.RawMessage {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) == nil {
		for _, key := range []string{"topics", "results", "conversations"} {
			if len(object) != 1 || object[key] == nil {
				continue
			}
			var items []json.RawMessage
			if json.Unmarshal(object[key], &items) != nil {
				break
			}
			n := 64 + len(key)
			count := 0
			for _, item := range items {
				n += utf8.RuneCount(item) + 1
				if n > maxResultChars {
					break
				}
				count++
			}
			out, _ := json.Marshal(map[string]any{key: items[:count], "truncated": true})
			return out
		}
	}
	return json.RawMessage(omittedResult)
}

func compact(history []backend.ChatMessage) {
	n := 0
	for _, msg := range history {
		n += utf8.RuneCountInString(msg.Content)
		for _, call := range msg.ToolCalls {
			n += utf8.RuneCountInString(call.Arguments) + len(call.Name) + len(call.ID)
		}
	}
	for i := range history {
		msg := &history[i]
		if n <= maxHistoryChars {
			break
		}
		if msg.Role == "tool" && utf8.RuneCountInString(msg.Content) > len(omittedResult) {
			n -= utf8.RuneCountInString(msg.Content) - len(omittedResult)
			msg.Content = omittedResult // preserve tool call IDs for protocol validity
		}
	}
}
