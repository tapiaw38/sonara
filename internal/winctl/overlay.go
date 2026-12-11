// Package winctl keeps a window above the others through the mango
// compositor (mmsg). Shared by the main window and the consultation window.
package winctl

import (
	"encoding/json"
	"os/exec"
	"sync"
)

type mangoClient struct {
	IsFloating bool `json:"is_floating"`
	IsOverlay  bool `json:"is_overlay"`
}

// Overlay toggles "always on top" for the focused window. The zero value is
// ready; one per window, since it remembers whether it floated that window.
type Overlay struct {
	mu      sync.Mutex
	floated bool
}

// Plan is the mmsg commands for one toggle. A tiled window is floated before
// it goes on top, and only a window floated here goes back to tiled.
func Plan(isOverlay, isFloating, weFloated bool) (cmds []string, nowFloated bool) {
	if isOverlay {
		cmds = append(cmds, "toggleoverlay")
		if weFloated {
			cmds = append(cmds, "togglefloating")
		}
		return cmds, false
	}
	if !isFloating {
		cmds = append(cmds, "togglefloating")
		weFloated = true
	}
	return append(cmds, "toggleoverlay"), weFloated
}

// Toggle switches the focused window, which is the caller's own window since
// it was just clicked. False when the compositor cannot be reached.
func (o *Overlay) Toggle() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	out, err := exec.Command("mmsg", "get", "focusing-client").Output()
	if err != nil {
		return false
	}
	var c mangoClient
	if err := json.Unmarshal(out, &c); err != nil {
		return false
	}
	cmds, nowFloated := Plan(c.IsOverlay, c.IsFloating, o.floated)
	for _, cmd := range cmds {
		if err := exec.Command("mmsg", "dispatch", cmd).Run(); err != nil {
			return false
		}
	}
	o.floated = nowFloated
	return true
}
