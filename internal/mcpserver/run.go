package mcpserver

import (
	"context"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sonara/internal/storage"
)

// Run connects stdio only; Wails and audio must never initialize in this mode.
func Run(ctx context.Context) error {
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	path := filepath.Join(base, "sonara", "sonara.db")
	database, openErr := storage.OpenExisting(path)
	access := Access{Err: openErr}
	if openErr == nil {
		defer database.Close()
		access.Reader = database.ConversationReader()
		access.Organizer = database.Organizer()
	}
	return New(access).Run(ctx, &mcp.StdioTransport{})
}
