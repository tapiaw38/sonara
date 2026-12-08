// Package chatcompletion implements the streaming tool protocol shared by text providers.
package chatcompletion

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"sonara/backend/internal/domain"
	"sonara/backend/usage"
)

type Endpoint struct {
	URL, Provider, Model, AuthHeader, AuthValue string
	// Azure supplies the model in the deployment URL only.
	ModelInURL bool
}

type function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type toolCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function function `json:"function"`
}

type message struct {
	Role       string     `json:"role"`
	Content    *string    `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type tool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

func Chat(ctx context.Context, client *http.Client, endpoint Endpoint, messages []domain.ChatMessage, specs []domain.ToolSpec, onDelta func(string)) (_ domain.ChatMessage, err error) {
	var request struct {
		Model         string          `json:"model,omitempty"`
		Messages      []message       `json:"messages"`
		Tools         []tool          `json:"tools,omitempty"`
		Stream        bool            `json:"stream"`
		StreamOptions map[string]bool `json:"stream_options"`
	}
	if !endpoint.ModelInURL {
		request.Model = endpoint.Model
	}
	request.Stream = true
	request.StreamOptions = map[string]bool{"include_usage": true}
	for _, msg := range messages {
		wire := message{Role: msg.Role, ToolCallID: msg.ToolCallID, Content: &msg.Content}
		if msg.Content == "" && len(msg.ToolCalls) != 0 {
			wire.Content = nil
		}
		for _, call := range msg.ToolCalls {
			wire.ToolCalls = append(wire.ToolCalls, toolCall{ID: call.ID, Type: "function", Function: function{call.Name, call.Arguments}})
		}
		request.Messages = append(request.Messages, wire)
	}
	for _, spec := range specs {
		definition := tool{Type: "function"}
		definition.Function.Name, definition.Function.Description, definition.Function.Parameters = spec.Name, spec.Description, spec.Parameters
		request.Tools = append(request.Tools, definition)
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("%s: %w", endpoint.Provider, err)
		}
	}()
	body, err := json.Marshal(request)
	if err != nil {
		return domain.ChatMessage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, bytes.NewReader(body))
	if err != nil {
		return domain.ChatMessage{}, err
	}
	req.Header.Set(endpoint.AuthHeader, endpoint.AuthValue)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	meter := usage.Start(ctx, endpoint.Provider, endpoint.Model, usage.Consultation)
	defer func() { meter.Finish(err == nil) }()
	resp, err := client.Do(req)
	if err != nil {
		return domain.ChatMessage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Do not reflect provider bodies, which may echo prompt or credentials.
		return domain.ChatMessage{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return readStream(ctx, io.LimitReader(resp.Body, 8<<20), meter, onDelta)
}

func readStream(ctx context.Context, r io.Reader, meter *usage.Meter, onDelta func(string)) (domain.ChatMessage, error) {
	var content strings.Builder
	calls := map[int]domain.ToolCall{}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return domain.ChatMessage{}, err
		}
		data, ok := bytes.CutPrefix(scanner.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		data = bytes.TrimSpace(data)
		if bytes.Equal(data, []byte("[DONE]")) {
			msg := domain.ChatMessage{Role: "assistant", Content: content.String()}
			indices := make([]int, 0, len(calls))
			for idx := range calls {
				indices = append(indices, idx)
			}
			slices.Sort(indices)
			for _, idx := range indices {
				call := calls[idx]
				if call.ID == "" || call.Name == "" {
					return domain.ChatMessage{}, fmt.Errorf("llamada de herramienta incompleta")
				}
				msg.ToolCalls = append(msg.ToolCalls, call)
			}
			return msg, nil
		}
		meter.Observe(data)
		var frame struct {
			Error   json.RawMessage `json:"error"`
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index int `json:"index"`
						toolCall
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(data, &frame); err != nil {
			return domain.ChatMessage{}, fmt.Errorf("evento de chat inválido: %w", err)
		}
		if len(frame.Error) != 0 && !bytes.Equal(frame.Error, []byte("null")) {
			return domain.ChatMessage{}, fmt.Errorf("el proveedor interrumpió el streaming")
		}
		if len(frame.Choices) == 0 {
			continue
		}
		delta := frame.Choices[0].Delta
		if delta.Content != "" {
			content.WriteString(delta.Content)
			if onDelta != nil {
				onDelta(delta.Content)
			}
		}
		for _, chunk := range delta.ToolCalls {
			call := calls[chunk.Index]
			call.ID += chunk.ID
			call.Name += chunk.Function.Name
			call.Arguments += chunk.Function.Arguments
			calls[chunk.Index] = call
		}
	}
	if err := scanner.Err(); err != nil {
		return domain.ChatMessage{}, err
	}
	return domain.ChatMessage{}, fmt.Errorf("el streaming terminó sin confirmación")
}
