//go:build !bindings

// Command sonara is the desktop app. Everything lives in internal/app; this
// file only embeds the frontend and the icon, which must sit beside it.
package main

import (
	"context"
	"embed"
	"fmt"
	"os"

	"sonara/internal/app"
	"sonara/internal/chatwin"
	"sonara/internal/mcpserver"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIcon []byte

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := mcpserver.Run(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, "Sonara MCP:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "chat" {
		if err := chatwin.Run(assets, appIcon, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "Sonara Consulta:", err)
			os.Exit(1)
		}
		return
	}
	if err := app.Run(assets, appIcon, os.Args[1:]); err != nil {
		println("Error:", err.Error())
		os.Exit(1)
	}
}
