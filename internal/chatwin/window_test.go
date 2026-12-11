package chatwin

import (
	"os"
	"os/exec"
	"testing"

	"sonara/internal/convtools"
)

func TestParseArgsReadsParentAnywhere(t *testing.T) {
	for _, tt := range []struct {
		args   []string
		kind   string
		id     string
		parent int
	}{
		{nil, convtools.All, "", 0},
		{[]string{"--parent", "42"}, convtools.All, "", 42},
		{[]string{"--topic", "t", "--parent", "42"}, convtools.Topic, "t", 42},
		{[]string{"--parent", "7", "--conversation", "c"}, convtools.Conversation, "c", 7},
	} {
		scope, parent, err := parseArgs(tt.args)
		if err != nil || scope.Kind != tt.kind || scope.ID != tt.id || parent != tt.parent {
			t.Errorf("%v: scope=%+v parent=%d err=%v", tt.args, scope, parent, err)
		}
	}
	for _, bad := range [][]string{{"--parent"}, {"--parent", "x"}, {"--parent", "-3"}, {"--topic"}} {
		if _, _, err := parseArgs(bad); err == nil {
			t.Errorf("%v: want error", bad)
		}
	}
}

func TestProcessAlive(t *testing.T) {
	// The test binary itself: alive, and the executable matches.
	if !processAlive(os.Getpid()) {
		t.Fatal("own process reported dead")
	}
	// A process that ran another program: alive but not Sonara, so it must
	// not keep the window open.
	other := exec.Command("sleep", "5")
	if err := other.Start(); err != nil {
		t.Skip(err)
	}
	if processAlive(other.Process.Pid) {
		t.Error("a different executable counted as the parent")
	}
	other.Process.Kill()
	other.Wait()
	if processAlive(other.Process.Pid) {
		t.Error("an exited process counted as alive")
	}
}
