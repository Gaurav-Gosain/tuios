package vt_test

import (
	"testing"

	"tuios.dev/vt"
)

// DECTCEM is a mode of the terminal. DECSC does not save it, DECRC does not
// restore it, and the two screens do not each keep their own.
func TestConform_CursorVisibilityIsOneMode(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		hidden bool
	}{
		{"DECTCEM reset hides the cursor", "\x1b[?25l", true},
		{"DECTCEM set shows the cursor", "\x1b[?25l\x1b[?25h", false},
		{"DECSTR shows the cursor", "\x1b[?25l\x1b[!p", false},
		{"the alternate screen starts with the cursor hidden as it was", "\x1b[?25l\x1b[?1049h", true},
		{"DECRC keeps a cursor hidden after DECSC", "\x1b7\x1b[?25l\x1b8", true},
		{"DECRC keeps a cursor shown after DECSC", "\x1b[?25l\x1b7\x1b[?25h\x1b8", false},
		{"DECRC with nothing saved keeps the cursor hidden", "\x1b[?25l\x1b8", true},
		{"mode 1048 keeps a cursor hidden after the save", "\x1b[?1048h\x1b[?25l\x1b[?1048l", true},
		{"mode 1048 keeps a cursor shown after the save", "\x1b[?25l\x1b[?1048h\x1b[?25h\x1b[?1048l", false},
		{"a cursor hidden on the alternate screen stays hidden after 1049", "\x1b[?1049h\x1b[?25l\x1b[?1049l", true},
		{"a cursor shown on the alternate screen stays shown after 1049", "\x1b[?25l\x1b[?1049h\x1b[?25h\x1b[?1049l", false},
		{"a cursor hidden on the alternate screen stays hidden after 47", "\x1b[?47h\x1b[?25l\x1b[?47l", true},
		{"a cursor shown on the alternate screen stays shown after 47", "\x1b[?25l\x1b[?47h\x1b[?25h\x1b[?47l", false},
		{"a cursor hidden on the alternate screen stays hidden after 1047", "\x1b[?1047h\x1b[?25l\x1b[?1047l", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			emu := vt.NewEmulator(6, 4)
			if _, err := emu.Write([]byte(tc.in)); err != nil {
				t.Fatal(err)
			}
			if got := emu.IsCursorHidden(); got != tc.hidden {
				t.Errorf("cursor hidden = %v, want %v", got, tc.hidden)
			}
		})
	}
}

// The visibility callback tells the client the state the emulator reports.
func TestConform_CursorVisibilityCallbackMatches(t *testing.T) {
	for _, in := range []string{
		"\x1b[?25l\x1b[?1049h\x1b[?25h\x1b[?1049l",
		"\x1b[?1049h\x1b[?25l\x1b[?1049l",
		"\x1b7\x1b[?25l\x1b8",
	} {
		t.Run(in, func(t *testing.T) {
			emu := vt.NewEmulator(6, 4)
			visible := true
			emu.SetCallbacks(vt.Callbacks{CursorVisibility: func(v bool) { visible = v }})
			if _, err := emu.Write([]byte(in)); err != nil {
				t.Fatal(err)
			}
			if visible == emu.IsCursorHidden() {
				t.Errorf("the last callback said visible = %v, the emulator says hidden = %v", visible, emu.IsCursorHidden())
			}
		})
	}
}
