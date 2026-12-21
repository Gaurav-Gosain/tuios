package snapshot

import (
	"fmt"
	"maps"
	"reflect"
	"testing"

	"tuios.dev/vt"
)

// Replay is the one encoder for the SNAP frames of stream-pane and of
// tuios gui-bridge: the bytes that rebuild a pane in a fresh emulator of the
// pane's size. A conformance corpus: each case is input to an emulator, its
// state, the bytes Replay makes of that state written to a second fresh
// emulator, and that one's state, which must match the first.
//
// Ways it can go wrong, each covered by a case:
//   - cells, styles, wide characters, history and soft wraps differ;
//   - the alternate screen comes back as 1049 when the guest used 1047 or
//     47, so leaving it does not do what the guest expects;
//   - the cursor lands elsewhere under origin mode, which counts rows from
//     the top margin;
//   - a mouse mode set before another is reset and turns reports off in an
//     emulator where the tracking modes share one state;
//   - the tab stops, the title, a pending wrap or a half-parsed sequence are
//     dropped (the gui-bridge's own encoder dropped all four);
//   - the kitty keyboard stack, the margins or the pen are dropped;
//   - the cursor DECSC or SCOSC saved is dropped, so a DECRC after the
//     snapshot puts the cursor at the top left.
func TestSnapshotVTRebuildsThePane(t *testing.T) {
	history := ""
	for i := range 40 {
		history += fmt.Sprintf("line %d\r\n", i)
	}
	cases := map[string]string{
		"plain":       "hello\r\nworld",
		"styles":      "\x1b[1;31mred\x1b[0m \x1b[4:3;38;2;10;20;30mcurly\x1b[0m \x1b[7mrev \x1b[0m\x1b[48;5;202m bg \x1b[0m",
		"wide":        "漢字 and 👍 end",
		"history":     history + "$ ",
		"wrap":        "0123456789012345678901234567890123456789abcdef",
		"modes":       "\x1b[?1h\x1b[?2004h\x1b[?1000h\x1b[?1006h\x1b[?25l\x1b[>1u\x1b[5 qtext",
		"mouse-order": "\x1b[?1002h\x1b[?1002l\x1b[?1000h\x1b[?1006h",
		"alt-1049":    "shell prompt\r\n\x1b[?1049h\x1b[2;3Hin vim\x1b[5;1H~",
		"alt-1047":    "shell prompt\r\n\x1b[?1047h\x1b[2;3Hin less",
		"margins":     "\x1b[2;8rinside\x1b[5;5H",
		"origin":      "\x1b[3;9r\x1b[?6h\x1b[2;4Hhere",
		"pen":         "abc\x1b[1;32m",
		"tabs":        "\x1b[3g\x1b[1;5H\x1bH\x1b[1;17H\x1bH\x1b[2;1H",
		"title":       "\x1b]2;a title\x07$ ",
		"pending":     "\x1b[1;35H123456",
		"half-parsed": "before\x1b[3",
		"saved":       "\x1b[3;7H\x1b[1;33m\x1b7\x1b[0m\x1b[8;2Hafter",
		"saved-sco":   "\x1b[4;9H\x1b[s\x1b[1;1Hx",
		"saved-alt":   "shell\x1b[2;5H\x1b7\x1b[?1049h\x1b[6;6H\x1b7\x1b[1;1Hin vim",
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			a := vt.New(40, 10)
			_, _ = a.Write([]byte(input))
			want := Capture(a, 40, 10, 0, 0)

			b := vt.New(40, 10)
			_, _ = b.Write(Replay(want))
			got := Capture(b, 40, 10, 0, 0)

			check := func(what string, w, g any) {
				t.Helper()
				if !reflect.DeepEqual(w, g) {
					t.Errorf("%s differs\nwant %v\n got %v", what, w, g)
				}
			}
			check("screen", want.Screen, got.Screen)
			check("scrollback", want.Scrollback, got.Scrollback)
			check("main screen under the alternate one", want.MainScreen, got.MainScreen)
			check("cursor", [2]int{want.CursorX, want.CursorY}, [2]int{got.CursorX, got.CursorY})
			check("alternate screen", want.IsAltScreen, got.IsAltScreen)
			check("cursor shape", want.CursorShape, got.CursorShape)
			check("kitty stack", want.KittyKbdStack, got.KittyKbdStack)
			check("margins", want.Margins, got.Margins)
			check("pen", want.Pen, got.Pen)
			check("tab stops", want.TabStops, got.TabStops)
			check("title", want.Title, got.Title)
			check("pending wrap", want.PendingWrap, got.PendingWrap)
			check("pending input", want.PendingInput, got.PendingInput)
			check("saved cursor", want.SavedCursor, got.SavedCursor)
			for _, m := range append([]int{6, 47, 1047, 1049}, snapshotModes...) {
				if want.Modes[m] != got.Modes[m] {
					t.Errorf("mode %d: want %v got %v (want %v)", m, want.Modes[m], got.Modes[m], maps.Clone(want.Modes))
				}
			}
		})
	}
}

// TestApplyCarriesKittyKeyboardOff checks that a pane without the kitty
// keyboard protocol stays without it on a client. The client encodes keys
// from its own emulator, so without the flag a guest that pushes flags with
// no query first switches the client to CSI u keys the pane cannot carry.
func TestApplyCarriesKittyKeyboardOff(t *testing.T) {
	a := vt.New(40, 10)
	a.DisableKittyKeyboardProtocol()
	state := Capture(a, 40, 10, 0, 0)
	if !state.KittyKbdUnavailable {
		t.Fatal("the state does not say the pane is without the protocol")
	}

	b := vt.New(40, 10)
	if err := Apply(b, state); err != nil {
		t.Fatal(err)
	}
	_, _ = b.Write([]byte("\x1b[>1u"))
	if got := b.KittyKeyboardFlags(); got != 0 {
		t.Errorf("the client took the push: flags = %d, want 0", got)
	}
}

// TestCursorShapeOnlyWhenAGuestSetOne: a pane no program styled must carry no
// cursor shape, so a client restoring it keeps its own default. guios applies
// the user's blink setting to that default. When the snapshot spelled the
// default as DECSCUSR 2, guios took it for a program's request for a steady
// block, and the cursor never blinked after an attach.
//
// Ways it can go wrong, each a case:
//   - an unstyled pane carries a shape, or its replay sends DECSCUSR;
//   - a guest's explicit steady block (2) is dropped as if it were the default;
//   - DECSCUSR 0 is dropped, and a client no longer blinks where the pane did;
//   - a shape restored from a snapshot is lost on the next capture.
func TestCursorShapeOnlyWhenAGuestSetOne(t *testing.T) {
	cases := []struct {
		name, input string
		want        int
	}{
		{"no program styled it", "$ ", 0},
		{"a steady block asked for", "\x1b[2 q", 2},
		{"DECSCUSR 0 is a blinking block", "\x1b[0 q", 1},
		{"a steady bar", "\x1b[6 q", 6},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := vt.New(20, 4)
			_, _ = a.Write([]byte(c.input))
			st := Capture(a, 20, 4, 0, 0)
			if st.CursorShape != c.want {
				t.Fatalf("captured shape %d, want %d", st.CursorShape, c.want)
			}
			b := vt.New(20, 4)
			_, _ = b.Write(Replay(st))
			if got := Capture(b, 20, 4, 0, 0).CursorShape; got != c.want {
				t.Errorf("after replay the shape is %d, want %d", got, c.want)
			}
			d := vt.New(20, 4)
			if err := Apply(d, st); err != nil {
				t.Fatal(err)
			}
			if got := Capture(d, 20, 4, 0, 0).CursorShape; got != c.want {
				t.Errorf("after apply the shape is %d, want %d", got, c.want)
			}
		})
	}
}
