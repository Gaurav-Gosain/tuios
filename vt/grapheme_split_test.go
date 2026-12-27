package vt_test

import (
	"slices"
	"strings"
	"testing"

	"tuios.dev/vt"
)

// TestEmulator_GraphemeSplitKeepsWidth checks that a cluster whose width
// changes with its last rune gets the same cells, widths included, and leaves
// the cursor in the same place wherever a Write boundary splits it.
//
// A comparison of String cannot see a width: a heart one column wide and a
// heart two columns wide read the same. tuitest's copy of this emulator had exactly that bug. A read ending between
// U+2764 and U+FE0F drew the heart one column wide and shifted the rest of the
// row, and the wide rune differential in e2e/tui failed or passed depending on
// where the kernel ended a PTY read. This pins the behaviour the copy is synced
// from.
func TestEmulator_GraphemeSplitKeepsWidth(t *testing.T) {
	const cols, rows = 12, 3
	const insert = "abcdef한글ij\r\x1b[4h"
	const margins = insert + "\x1b[?69h\x1b[3;8s"
	for _, tc := range []struct {
		name string
		in   string
	}{
		{"presentation selector", "ab❤️❤️❤️cd"},
		{"insert before a wide cell", insert + "\x1b[7G❤️"},
		{"insert inside margins", margins + "\x1b[4G❤️"},
		{"insert just left of margins", margins + "\x1b[2G❤️"},
		{"insert right of margins", margins + "\x1b[9G❤️"},
		{"insert at the last column", insert + "\x1b[12G❤️z"},
		{"insert up to the right margin", margins + "\x1b[7G❤️"},
		{"insert at the right margin", margins + "\x1b[8G❤️z"},
		{"insert on the next row", margins + "\x1b[2;3H한글\x1b[1;8H❤️"},
		{"insert without wrapping", margins + "\x1b[?7l\x1b[8G❤️"},
		{"insert on alternate screen", "\x1b[?1049h" + insert + "❤️"},
		{"insert before protected text", "\x1b[1\"q\x1b[32m" + insert + "\x1b[0\"q\x1b[m❤️\x1b[?2K"},
		{"insert protected text", insert + "\x1b[1\"q❤️\x1b[?2K"},
		{"insert ZWJ sequence", insert + "❤️\u200d🔥"},
		{"insert skin tone", insert + "☝🏻"},
		{"insert flag", insert + "🇦🇪"},
		{"insert combining mark", insert + "e\u0301"},
		{"insert text selector", insert + "⌚\ufe0e"},
		{"keycap", "1️⃣x"},
		{"selector at the right margin", "0123456789a❤️z"},
		{"selector at the last two columns", "0123456789❤️z"},
		{"selector right of the side margins", "\x1b[?69h\x1b[3;6s\x1b[1;12H\u200b1️⃣1️⃣x"},
		{"selector then styled text", "❤️\x1b[1mb\x1b[0m"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.in)
			whole := vt.NewEmulator(cols, rows)
			defer whole.Close()
			if _, err := whole.Write(data); err != nil {
				t.Fatalf("Write: %v", err)
			}
			wantCursor := whole.CursorPosition()

			for at := 1; at < len(data); at++ {
				split := vt.NewEmulator(cols, rows)
				if _, err := split.Write(data[:at]); err != nil {
					t.Fatalf("Write: %v", err)
				}
				if _, err := split.Write(data[at:]); err != nil {
					t.Fatalf("Write: %v", err)
				}
				for y := range rows {
					for x := range cols {
						w, g := whole.CellAt(x, y), split.CellAt(x, y)
						if !diffEqualCell(w, g) {
							t.Errorf("split at byte %d: cell (%d,%d) is %+v, want %+v", at, x, y, g, w)
						}
					}
				}
				if got, want := split.ProtectedCells(false), whole.ProtectedCells(false); !slices.Equal(got, want) {
					t.Errorf("split at byte %d: protected cells %v, want %v", at, got, want)
				}
				if got := split.CursorPosition(); got != wantCursor {
					t.Errorf("split at byte %d: cursor at %v, want %v", at, got, wantCursor)
				}
				if got, want := split.CursorPendingWrap(), whole.CursorPendingWrap(); got != want {
					t.Errorf("split at byte %d: pending wrap %v, want %v", at, got, want)
				}
				split.Close()
			}
		})
	}
}

// TestEmulator_SplitGraphemeVisibleImmediately checks the other half of the
// contract: a cluster arriving at the end of a Write must be on screen right
// away. Buffering it until the next Write would make the last character of a
// shell prompt invisible until the next byte of output arrived.
func TestEmulator_SplitGraphemeVisibleImmediately(t *testing.T) {
	emu := vt.NewEmulator(80, 24)
	defer emu.Close()

	if _, err := emu.WriteString("prompt ❯"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got := emu.String(); !strings.Contains(got, "prompt ❯") {
		t.Fatalf("trailing grapheme not rendered after Write: %q", got)
	}

	if _, err := emu.WriteString("́"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got := emu.String()
	if strings.Contains(got, "❯❯") {
		t.Fatalf("continuation duplicated the open cluster: %q", got)
	}
	if !strings.Contains(got, "prompt ❯́") {
		t.Fatalf("continuation did not extend the open cluster: %q", got)
	}
}
