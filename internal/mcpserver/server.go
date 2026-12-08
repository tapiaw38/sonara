package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sonara/internal/convtools"
)

func New(access Access) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "Sonara", Version: "1.0.0"}, nil)
	falseHint, trueHint := false, true
	annotations := map[convtools.Kind]*mcp.ToolAnnotations{
		convtools.Read:   {ReadOnlyHint: true},
		convtools.Modify: {DestructiveHint: &falseHint, IdempotentHint: true},
		convtools.Delete: {DestructiveHint: &trueHint, IdempotentHint: true},
	}
	for _, t := range convtools.Catalog(access) {
		mcp.AddTool(s, &mcp.Tool{
			Name: t.Name, Description: t.Description, Annotations: annotations[t.Kind],
			InputSchema: t.InputSchema, OutputSchema: t.OutputSchema,
		}, func(ctx context.Context, _ *mcp.CallToolRequest, in json.RawMessage) (*mcp.CallToolResult, json.RawMessage, error) {
			out, err := t.Run(ctx, in)
			return nil, out, err
		})
	}
	registerPrompts(s, access)
	return s
}
