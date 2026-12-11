package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sonara/internal/convtools"
)

func registerPrompts(s *mcp.Server, access Access) {
	for _, definition := range []struct {
		name       string
		topic, ask bool
	}{
		{"summarize_conversation", false, false}, {"summarize_topic", true, false},
		{"ask_conversation", false, true}, {"ask_topic", true, true},
	} {
		d := definition
		args := []*mcp.PromptArgument{{Name: "id", Required: true}}
		if d.topic {
			args = []*mcp.PromptArgument{{Name: "topic", Required: true}}
		}
		if d.ask {
			args = append(args, &mcp.PromptArgument{Name: "question", Required: true})
		}
		s.AddPrompt(&mcp.Prompt{Name: d.name, Description: "Usar la IA del cliente sin gastar créditos de Sonara", Arguments: args}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			if access.Err != nil {
				return nil, access.Err
			}
			var content any
			var err error
			if d.topic {
				if err = convtools.RequireTopics(access); err != nil {
					return nil, err
				}
				content, err = access.Reader.GetTopicContext(req.Params.Arguments["topic"], 0)
			} else {
				content, err = access.Reader.GetConversation(req.Params.Arguments["id"], 0, 0)
			}
			if err != nil {
				return nil, err
			}
			raw, err := json.Marshal(content)
			if err != nil {
				return nil, err
			}
			instruction := "Resumí decisiones, pendientes con responsable y temas abiertos, en el idioma de la conversación. "
			if d.topic {
				instruction += "Indicá de qué conversación sale cada punto. "
			}
			if d.ask {
				instruction = "Respondé sólo con lo que aparece en el contenido. Citá conversación y turno de cada afirmación. Pregunta: " + req.Params.Arguments["question"] + ". "
			}
			instruction += "Si el contenido está incompleto, decilo y usá get_conversation o get_topic_context para leer lo restante."
			message := fmt.Sprintf("%s\n\nContenido de Sonara:\n%s", instruction, raw)
			return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{{Role: mcp.Role("user"), Content: &mcp.TextContent{Text: message}}}}, nil
		})
	}
}
