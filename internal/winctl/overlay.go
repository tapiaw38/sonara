// Package winctl keeps a window above the others through the mango
// compositor (mmsg). Shared by the main window and the consultation window.
package winctl

import (
	"context"
	"encoding/json"
	"os/exec"
	"sync"
	"time"
)

type mangoClient struct {
	PID        int  `json:"pid"`
	IsFloating bool `json:"is_floating"`
	IsOverlay  bool `json:"is_overlay"`
}

// focused reads the focused window from the compositor; a variable so tests
// can stand in for mmsg.
var focused = func() (mangoClient, error) {
	var c mangoClient
	out, err := exec.Command("mmsg", "get", "focusing-client").Output()
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(out, &c)
	return c, err
}

// dispatch runs one mmsg command on the focused window.
var dispatch = func(cmd string) error { return exec.Command("mmsg", "dispatch", cmd).Run() }

// Available reports whether the mango compositor can be driven at all.
func Available() bool {
	_, err := exec.LookPath("mmsg")
	return err == nil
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
	c, err := focused()
	if err != nil {
		return false
	}
	return o.apply(c)
}

func (o *Overlay) apply(c mangoClient) bool {
	cmds, nowFloated := Plan(c.IsOverlay, c.IsFloating, o.floated)
	for _, cmd := range cmds {
		if err := dispatch(cmd); err != nil {
			return false
		}
	}
	o.floated = nowFloated
	return true
}

// PinWhenFocused puts the window of process pid on top once the compositor
// focuses it. mmsg only acts on the focused window, so it waits for a newly
// opened window to take focus rather than pin whatever had it. True when the
// window ends up on top; false on timeout, cancel, or no compositor.
func (o *Overlay) PinWhenFocused(ctx context.Context, pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if c, err := focused(); err == nil && c.PID == pid {
			if c.IsOverlay {
				return true
			}
			o.mu.Lock()
			defer o.mu.Unlock()
			return o.apply(c)
		} else if err != nil && !Available() {
			return false
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
}
