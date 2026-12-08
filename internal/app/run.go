package app

import (
	"context"
	"fmt"
	"io/fs"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Run opens the Sonara window and blocks until it closes. assets is the built
// frontend and icon the window icon; both are embedded by package main, which
// is the only place that can reach those directories.
func Run(assets fs.FS, icon []byte, args []string) error {
	id, err := openArgument(args)
	if err != nil {
		return err
	}
	app := NewApp()
	app.requestedSession = id
	var startup sync.Once
	return wails.Run(&options.App{
		Title:            "Sonara",
		Width:            1024,
		Height:           768,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0},
		Linux:            &linux.Options{Icon: icon, WindowIsTranslucent: true},
		OnShutdown:       app.shutdown,
		Bind:             []any{app},
		// Wails v2 on Linux runs OnStartup before checking the single-instance
		// lock. Only the process that loads the window may create a session or
		// start the bridge.
		OnDomReady: func(ctx context.Context) {
			startup.Do(func() { app.startup(ctx) })
			runtime.WindowExecJS(ctx, `window.__sonaraReady = true; window.dispatchEvent(new Event('sonara:ready'));`)
		},
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "sonara-main", OnSecondInstanceLaunch: app.secondLaunch},
	})
}

func openArgument(args []string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	if len(args) == 2 && args[0] == "--open" && strings.TrimSpace(args[1]) != "" {
		return args[1], nil
	}
	return "", fmt.Errorf("uso: sonara [--open id]")
}

func (a *App) secondLaunch(data options.SecondInstanceData) {
	id, err := openArgument(data.Args)
	a.mu.Lock()
	ctx := a.ctx
	if err == nil && id != "" {
		a.requestedSession = id
	}
	a.mu.Unlock()
	if ctx == nil {
		return
	}
	runtime.WindowUnminimise(ctx)
	runtime.WindowShow(ctx)
	if err == nil && id != "" {
		runtime.EventsEmit(ctx, "session:open-requested", id)
	}
}

// TakeRequestedSession handles launches that predate the frontend listener.
func (a *App) TakeRequestedSession() (RequestedSession, error) {
	a.mu.Lock()
	id, db := a.requestedSession, a.store
	a.requestedSession = ""
	a.mu.Unlock()
	if id == "" {
		return RequestedSession{}, nil
	}
	if db == nil {
		return RequestedSession{}, fmt.Errorf("sin persistencia disponible")
	}
	mode, err := db.ConversationReader().SessionMode(id)
	if err != nil {
		return RequestedSession{}, err
	}
	return RequestedSession{ID: id, Mode: mode}, nil
}

type RequestedSession struct {
	ID   string `json:"id"`
	Mode string `json:"mode"`
}
