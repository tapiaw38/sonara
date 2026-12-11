package winctl

import (
	"context"
	"errors"
	"testing"
	"time"
)

// fakeMango stands in for mmsg: a focus sequence and the commands received.
func fakeMango(t *testing.T, seq ...mangoClient) *[]string {
	t.Helper()
	var sent []string
	i := 0
	oldFocused, oldDispatch := focused, dispatch
	focused = func() (mangoClient, error) {
		if len(seq) == 0 {
			return mangoClient{}, errors.New("sin compositor")
		}
		c := seq[min(i, len(seq)-1)]
		i++
		return c, nil
	}
	dispatch = func(cmd string) error { sent = append(sent, cmd); return nil }
	t.Cleanup(func() { focused, dispatch = oldFocused, oldDispatch })
	return &sent
}

func TestPinWhenFocusedWaitsForOwnWindow(t *testing.T) {
	sent := fakeMango(t, mangoClient{PID: 1}, mangoClient{PID: 1}, mangoClient{PID: 42})
	var o Overlay
	if !o.PinWhenFocused(context.Background(), 42, time.Second) {
		t.Fatal("debe pinear cuando la ventana propia toma el foco")
	}
	if len(*sent) != 2 || (*sent)[0] != "togglefloating" || (*sent)[1] != "toggleoverlay" {
		t.Fatalf("debe flotar y poner encima la ventana propia, dio %v", *sent)
	}
}

func TestPinWhenFocusedNeverPinsAnotherWindow(t *testing.T) {
	sent := fakeMango(t, mangoClient{PID: 1})
	var o Overlay
	if o.PinWhenFocused(context.Background(), 42, 250*time.Millisecond) {
		t.Fatal("sin foco propio no debe informar éxito")
	}
	if len(*sent) != 0 {
		t.Fatalf("no debe tocar otra ventana, mandó %v", *sent)
	}
}

func TestPinWhenFocusedKeepsWindowAlreadyOnTop(t *testing.T) {
	sent := fakeMango(t, mangoClient{PID: 42, IsOverlay: true, IsFloating: true})
	var o Overlay
	if !o.PinWhenFocused(context.Background(), 42, time.Second) || len(*sent) != 0 {
		t.Fatalf("ya encima: nada que hacer, mandó %v", *sent)
	}
}

func TestPinnedThenToggleUnpinsAndRestoresTiling(t *testing.T) {
	sent := fakeMango(t, mangoClient{PID: 42}, mangoClient{PID: 42, IsOverlay: true, IsFloating: true})
	var o Overlay
	o.PinWhenFocused(context.Background(), 42, time.Second)
	*sent = nil
	if !o.Toggle() {
		t.Fatal("el botón debe poder despinear")
	}
	if len(*sent) != 2 || (*sent)[0] != "toggleoverlay" || (*sent)[1] != "togglefloating" {
		t.Fatalf("despinear debe sacar el overlay y volver a tiled, dio %v", *sent)
	}
}

func TestOverlayPlanFloatsTiledWindowBeforeOverlay(t *testing.T) {
	cmds, floated := Plan(false, false, false)
	if len(cmds) != 2 || cmds[0] != "togglefloating" || cmds[1] != "toggleoverlay" {
		t.Fatalf("una ventana tileada debe flotarse antes del overlay, dio %v", cmds)
	}
	if !floated {
		t.Fatal("debe recordar que la flotamos nosotros")
	}
}

func TestOverlayPlanKeepsUserFloatingWindowFloating(t *testing.T) {
	cmds, floated := Plan(false, true, false)
	if len(cmds) != 1 || cmds[0] != "toggleoverlay" {
		t.Fatalf("una ventana ya flotante no debe re-flotarse, dio %v", cmds)
	}
	if floated {
		t.Fatal("no la flotamos nosotros, no hay que devolverla a tiled")
	}
}

func TestOverlayPlanRestoresTilingOnlyIfWeFloated(t *testing.T) {
	cmds, floated := Plan(true, true, true)
	if len(cmds) != 2 || cmds[1] != "togglefloating" {
		t.Fatalf("debe devolver a tiled lo que flotamos, dio %v", cmds)
	}
	if floated {
		t.Fatal("tras apagar ya no queda nada flotado por nosotros")
	}

	cmds, _ = Plan(true, true, false)
	if len(cmds) != 1 || cmds[0] != "toggleoverlay" {
		t.Fatalf("no debe des-flotar una ventana que el usuario floto, dio %v", cmds)
	}
}
