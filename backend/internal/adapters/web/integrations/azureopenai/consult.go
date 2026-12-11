package azureopenai

import (
	"context"
	"fmt"

	"sonara/backend/internal/adapters/web/integrations/chatcompletion"
	"sonara/backend/internal/domain"
)

func (g *Gateway) ChatWithTools(ctx context.Context, messages []domain.ChatMessage, tools []domain.ToolSpec, onDelta func(string)) (domain.ChatMessage, error) {
	cfg := g.config()
	if cfg.APIKey == "" || cfg.Endpoint == "" || cfg.ChatAPIVersion == "" || cfg.ChatDeployment == "" {
		return domain.ChatMessage{}, fmt.Errorf("Azure OpenAI no está configurado")
	}
	endpoint := chatcompletion.Endpoint{
		URL: g.chatURL(cfg), Provider: "azure", Model: cfg.ChatDeployment, ModelInURL: true,
		AuthHeader: "api-key", AuthValue: cfg.APIKey,
	}
	return chatcompletion.Chat(ctx, g.client, endpoint, messages, tools, onDelta)
}
