package client

import (
	"context"
	"fmt"

	"sonara/backend/internal/adapters/web/integrations/providers"
	"sonara/backend/internal/domain"
	"sonara/backend/usage"
)

type ChatMessage = domain.ChatMessage
type ToolSpec = domain.ToolSpec
type ToolCall = domain.ToolCall

// Consult uses exactly one provider, defaulting to the current text provider.
func (c *Client) Consult(ctx context.Context, provider string, messages []ChatMessage, tools []ToolSpec, onDelta func(string)) (ChatMessage, error) {
	if provider == "" {
		provider = c.TextProvider()
	}
	var gateway providers.ToolChatter
	switch provider {
	case providers.OpenAI:
		gateway = c.provider
	case providers.Azure:
		gateway = c.azure
	case providers.DeepSeek:
		gateway = c.deepseek
	default:
		return ChatMessage{}, fmt.Errorf("el proveedor %q no admite consultas", provider)
	}
	if !c.ProviderReady(provider) {
		return ChatMessage{}, fmt.Errorf("el proveedor %q no está configurado", provider)
	}
	return gateway.ChatWithTools(usage.With(ctx, c.usageRecorder, usage.Consultation), messages, tools, onDelta)
}
