package app

import (
	"errors"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestSlowCommandsDropsOldRowsOnReopen(t *testing.T) {
	m := paletteReachOS(t)
	m.OpenSlowCommands()
	first := slowCmdsListedMsg{gen: m.slowCmds.gen, rows: []session.SlowCommand{{Cmdline: "old"}}}
	m.slowCmdsListed(first)
	if len(m.slowCmdsRows()) != 1 {
		t.Fatal("The first list is empty.")
	}
	m.CloseSlowCommands()
	if m.OpenSlowCommands() == nil {
		t.Fatal("The list did not request an update.")
	}
	m.slowCmdsListed(first)
	if len(m.slowCmdsRows()) != 0 {
		t.Error("The list shows an old command during the update.")
	}
	m.slowCmdsListed(slowCmdsListedMsg{gen: m.slowCmds.gen, err: errors.New("timeout")})
	if len(m.slowCmdsRows()) != 0 {
		t.Error("The list shows an old command after the error.")
	}
	m.slowCmdsAccept()
	if !m.SlowCommandsOpen() {
		t.Fatal("Enter selected an old command.")
	}
}
