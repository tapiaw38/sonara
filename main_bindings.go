//go:build bindings

package main

import (
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"sonara/internal/app"
	"sonara/internal/chatwin"
)

// Generate the shared bundle's bindings together, without starting either app.
func main() {
	if err := wails.Run(&options.App{Bind: []any{app.NewApp(), &chatwin.App{}}}); err != nil {
		log.Fatal(err)
	}
}
