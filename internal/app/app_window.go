package app

import (
	"context"
	"os/exec"
	"time"
)

// ToggleAlwaysOnTop keeps the main window above the others (mango compositor).
func (a *App) ToggleAlwaysOnTop() bool { return a.overlay.Toggle() }

func (a *App) ClaimWindowFocus() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	exec.CommandContext(ctx, "wlrctl", "toplevel", "focus", "app-id:sonara").Run()
}
