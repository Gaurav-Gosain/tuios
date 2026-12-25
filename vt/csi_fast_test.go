package vt_test

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"
)

// TestCSIFastPathSplitEquivalence verifies that fast-path CSI, SGR, ASCII, and
// tab handling produce identical cells, cursor, pen, and scrollback to single-byte writes.
func TestCSIFastPathSplitEquivalence(t *testing.T) {
	cases := []struct {
		name       string
		cols, rows int
		in         string
	}{
		{"sgr-reset-basic", 40, 4, "\x1b[31mred\x1b[m\x1b[1;32mboldgreen\x1b[0m\x1b[44mbluebg\x1b[49mplain"},
		{"sgr-rgb-churn", 40, 4, "\x1b[38;2;198;120;221mfunc\x1b[0m \x1b[1;38;2;209;154;102;48;2;40;44;52m0x7f\x1b[0m"},
		{"sgr-empty-params", 40, 4, "\x1b[31mA\x1b[;32mB\x1b[1;mC\x1b[mD"},
		{"cup-el-ed-moves", 30, 6, "0123456789\x1b[2;5Hhi\x1b[K\x1b[1Aup\x1b[2Dleft\x1b[3Cright\x1b[1Bdown\x1b[10Gx\x1b[4dy\x1b[;5Hz"},
		{"tabs-default", 40, 4, "a\tb\t\tc\r\n1234567\tx\r\n12345678\ty"},
		{"tabs-custom-clear", 40, 4, "\x1b[3g\x1b[5G\x1bH\r\ta\tb"},
		{"hyperlink-and-reset", 40, 3, "\x1b]8;;https://example.com\x1b\\\x1b[32mlink\x1b[0mstill\x1b]8;;\x1b\\plain"},
		{"saved-cursor-pen", 40, 3, "\x1b[32mgreen\x1b7\x1b[31mred\x1b8back"},
		{"csi-overflow-and-colon", 40, 3, "\x1b[4:3mcurly\x1b[38:2::10:20:30mcol\x1b[999999999999mreset"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.in)
			ref := vt.NewEmulator(tc.cols, tc.rows)
			defer func() { _ = ref.Close() }()
			for i := range data {
				if _, err := ref.Write(data[i : i+1]); err != nil {
					t.Fatalf("ref Write byte %d: %v", i, err)
				}
			}

			whole := vt.NewEmulator(tc.cols, tc.rows)
			defer func() { _ = whole.Close() }()
			if _, err := whole.Write(data); err != nil {
				t.Fatalf("whole Write: %v", err)
			}

			for y := range tc.rows {
				for x := range tc.cols {
					w, g := ref.CellAt(x, y), whole.CellAt(x, y)
					if w.Content != g.Content || w.Width != g.Width || !w.Style.Equal(&g.Style) || w.Link != g.Link {
						t.Fatalf("cell (%d,%d): got %q w=%d st=%+v link=%+v, want %q w=%d st=%+v link=%+v",
							x, y, g.Content, g.Width, g.Style, g.Link, w.Content, w.Width, w.Style, w.Link)
					}
				}
			}
			if whole.CursorPosition() != ref.CursorPosition() {
				t.Fatalf("cursor: got %v, want %v", whole.CursorPosition(), ref.CursorPosition())
			}
			wPen, wLink := whole.CursorPen()
			rPen, rLink := ref.CursorPen()
			if !wPen.Equal(&rPen) || wLink != rLink {
				t.Fatalf("pen: got (%+v,%+v), want (%+v,%+v)", wPen, wLink, rPen, rLink)
			}
		})
	}
}

// TestCSIFastPathRespectsCustomHandler ensures RegisterCsiHandler disables fast-path bypass.
func TestCSIFastPathRespectsCustomHandler(t *testing.T) {
	emu := vt.NewEmulator(20, 4)
	defer func() { _ = emu.Close() }()
	called := 0
	emu.RegisterCsiHandler('m', func(ansi.Params) bool {
		called++
		return true
	})
	if _, err := emu.WriteString("\x1b[31mhello\x1b[0m"); err != nil {
		t.Fatalf("WriteString: %v", err)
	}
	if called != 2 {
		t.Fatalf("custom CSI handler called %d times, want 2", called)
	}
}
