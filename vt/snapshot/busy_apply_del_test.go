package snapshot_test

import (
	"testing"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func TestApplyScreenDirectSanitizesDEL(t *testing.T) {
	live := vt.NewEmulator(10, 2)
	_, _ = live.Write([]byte("abcdef"))
	_ = live.CellAt(0, 0)

	blob := []byte{
		1,
		10,
		3,
		0, 3,
		5, 'A',
		5, 0x7f,
		5, 'B',
	}
	state := &snapshot.State{
		Width:        10,
		Height:       2,
		Styles:       []snapshot.StyleState{{}},
		PackedScreen: blob,
	}
	if err := snapshot.Apply(live, state); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := live.CellAt(1, 0)
	if got != nil && got.Content == "\x7f" {
		t.Fatalf("cell (1,0) kept raw DEL 0x7f: %+v", *got)
	}
}
