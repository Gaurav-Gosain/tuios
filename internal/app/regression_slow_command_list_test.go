package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestSlowCommandsClearOldRowsOnOpen(t *testing.T) {
	m := &OS{}
	m.SetInboxVerbCaller(func(string, map[string]any, time.Duration) (json.RawMessage, error) { return nil, nil }, nil)
	m.AttachedHost = "build"
	m.slowCmds.rows = []session.SlowCommand{{Name: "previous pane"}}
	if m.OpenSlowCommands() == nil {
		t.Fatal("The list did not start to load.")
	}
	if len(m.slowCmdsRows()) != 0 {
		t.Fatal("The old commands are still available.")
	}
	m.slowCmdsAccept()
	if !m.SlowCommandsOpen() {
		t.Fatal("Enter followed an old command.")
	}
}
