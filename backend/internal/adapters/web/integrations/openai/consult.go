package openai

import (
	"context"
	"fmt"

	"sonara/backend/internal/adapters/web/integrations/chatcompletion"
	"sonara/backend/internal/domain"
)

func (g *gateway) ChatWithTools(ctx context.Context, messages []domain.ChatMessage, tools []domain.ToolSpec, onDelta func(string)) (domain.ChatMessage, error) {
	key := g.configuredKey()
	if key == "" {
		return domain.ChatMessage{}, fmt.Errorf("OpenAI no está configurado")
	}
	endpoint := chatcompletion.Endpoint{
		URL: g.cfg.OpenAIBaseURL + "/chat/completions", Provider: "openai", Model: g.cfg.FastModel,
		AuthHeader: "Authorization", AuthValue: "Bearer " + key,
	}
	return chatcompletion.Chat(ctx, g.client, endpoint, messages, tools, onDelta)
}
