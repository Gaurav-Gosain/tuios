package vt_test

import (
	"testing"

	"tuios.dev/vt"
)

// TestUTF8FastPathSplitEquivalence verifies that fast-path UTF-8 runs match
// single-byte writes cell-for-cell across combining marks, wide wraps, and REP.
func TestUTF8FastPathSplitEquivalence(t *testing.T) {
	cases := []struct {
		name       string
		cols, rows int
		in         string
	}{
		{"cjk-combining", 10, 3, "日本語\u0301テスト"},
		{"hangul-jamo", 10, 3, "한\u11A8글테스트"},
		{"latin-combining", 10, 3, "café\u0301 naïve"},
		{"wide-wrap-odd", 7, 4, "日本語のターミナル出力"},
		{"wide-wrap-even", 8, 4, "日本語のターミナル出力"},
		{"wide-overwrite", 8, 2, "日本語a\r\x1b[1Cx\r\x1b[2C世"},
		{"box-braille-emoji", 20, 3, "╭──╮⠋⠙ 🚀 ✅ ⚠️ 👨‍👩‍👧‍👦 🇺🇸"},
		{"rep-after-cjk", 16, 2, "日\x1b[3b─\x1b[4b"},
		{"no-autowrap-wide", 5, 2, "\x1b[?7l日本語テスト"},
		{"margins-wide", 10, 3, "\x1b[?69h\x1b[2;7s日本語テスト"},
		{"scroll-wide", 6, 2, "日本語\r\n한국어\r\n╭──╮\r\nテスト"},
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
					if w.Content != g.Content || w.Width != g.Width || !w.Style.Equal(&g.Style) {
						t.Fatalf("cell (%d,%d): got %q w=%d, want %q w=%d",
							x, y, g.Content, g.Width, w.Content, w.Width)
					}
				}
			}
			if whole.CursorPosition() != ref.CursorPosition() {
				t.Fatalf("cursor: got %v, want %v", whole.CursorPosition(), ref.CursorPosition())
			}
			if whole.CursorPendingWrap() != ref.CursorPendingWrap() {
				t.Fatalf("pendingWrap: got %v, want %v", whole.CursorPendingWrap(), ref.CursorPendingWrap())
			}
			if whole.LastPrinted() != ref.LastPrinted() {
				t.Fatalf("LastPrinted: got %q, want %q", whole.LastPrinted(), ref.LastPrinted())
			}
			ocW, okW := whole.OpenCluster()
			ocR, okR := ref.OpenCluster()
			if okW != okR || ocW != ocR {
				t.Fatalf("OpenCluster: got (%+v,%v), want (%+v,%v)", ocW, okW, ocR, okR)
			}
			if whole.ScrollbackLen() != ref.ScrollbackLen() {
				t.Fatalf("ScrollbackLen: got %d, want %d", whole.ScrollbackLen(), ref.ScrollbackLen())
			}
			for i := range ref.ScrollbackLen() {
				if whole.ScrollbackLine(i).String() != ref.ScrollbackLine(i).String() {
					t.Fatalf("scrollback %d: got %q, want %q", i, whole.ScrollbackLine(i).String(), ref.ScrollbackLine(i).String())
				}
			}
		})
	}
}
