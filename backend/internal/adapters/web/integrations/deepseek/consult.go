package deepseek

import (
	"context"

	"sonara/backend/internal/adapters/web/integrations/chatcompletion"
	"sonara/backend/internal/domain"
)

func (g *Gateway) ChatWithTools(ctx context.Context, messages []domain.ChatMessage, tools []domain.ToolSpec, onDelta func(string)) (domain.ChatMessage, error) {
	key := g.key()
	if key == "" {
		return domain.ChatMessage{}, ErrNotConfigured
	}
	endpoint := chatcompletion.Endpoint{
		URL: g.cfg.DeepSeekBaseURL + "/chat/completions", Provider: "deepseek", Model: g.cfg.DeepSeekModelFast,
		AuthHeader: "Authorization", AuthValue: "Bearer " + key,
	}
	return chatcompletion.Chat(ctx, g.client, endpoint, messages, tools, onDelta)
}
