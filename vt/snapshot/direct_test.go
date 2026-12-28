package snapshot

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"tuios.dev/vt"
	"tuios.dev/vt/internal/snapbridge"
)

func withoutDirectRows(t *testing.T, fn func()) {
	t.Helper()
	a, b, c, d := snapbridge.PackScreen, snapbridge.PackScrollback, snapbridge.ApplyScrollback, snapbridge.ApplyScreen
	if a == nil || b == nil || c == nil || d == nil {
		t.Skip("this build has no direct rows")
	}
	snapbridge.PackScreen, snapbridge.PackScrollback, snapbridge.ApplyScrollback, snapbridge.ApplyScreen = nil, nil, nil, nil
	defer func() {
		snapbridge.PackScreen, snapbridge.PackScrollback, snapbridge.ApplyScrollback, snapbridge.ApplyScreen = a, b, c, d
	}()
	fn()
}

func randomPaneText(rng *rand.Rand, alt bool) string {
	pieces := []string{
		"plain ", "日本", "🚀", "é", "e" + string(rune(0x301)), "\t", "\r\n", "\r\n", "\x1b[1m", "\x1b[0m", "\x1b[31m", "\x1b[48;5;200m",
		"\x1b[38;2;1;2;3m", "\x1b[4:3;58;5;9m", "\x1b]8;;https://example.com/a\x1b\\", "\x1b]8;;\x1b\\", "\x1b[K", "\x1b[3C", "\x1b[2A",
		strings.Repeat("wrap ", 12),
	}
	var b strings.Builder
	for i := range 400 {
		if alt && i == 300 {
			b.WriteString("\x1b[?1049h")
		}
		b.WriteString(pieces[rng.IntN(len(pieces))])
	}
	return b.String()
}

// TestDirectRowsAndTheirFallbackAgree captures and applies random panes with
// the direct row code of package vt and with the cell by cell code that a
// build without it uses, such as the one for a browser. Each reads what the
// other wrote, and both give the same pane.
func TestDirectRowsAndTheirFallbackAgree(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))
	for round := range 60 {
		w, h := 5+rng.IntN(60), 2+rng.IntN(12)
		src := vt.NewEmulator(w, h)
		_, _ = src.Write([]byte(randomPaneText(rng, round%3 == 0)))
		capture := func() *State {
			state, finish := CapturePacked(src, w, h, DefaultScrollback, 0)
			finish()
			return state
		}
		direct := capture()
		var plain *State
		withoutDirectRows(t, func() { plain = capture() })

		shown := func(state *State) string {
			dst := vt.NewEmulator(w, h)
			defer func() { _ = dst.Close() }()
			if err := Apply(dst, state); err != nil {
				t.Fatal(err)
			}
			var b strings.Builder
			for y := range h {
				for x := range w {
					fmt.Fprintf(&b, "%v %v|", dst.CellAt(x, y), dst.MainCellAt(x, y))
				}
			}
			for i := range dst.ScrollbackLen() {
				wrapped, _ := dst.ScrollbackSoftWrapped(i)
				fmt.Fprintf(&b, "%v %v %v\n", dst.ScrollbackLine(i), wrapped, dst.ScrollbackPadded(i))
			}
			return b.String()
		}
		want := shown(direct)
		if got := shown(plain); got != want {
			t.Fatalf("round %d: the rows captured cell by cell show another pane", round)
		}
		withoutDirectRows(t, func() {
			if shown(direct) != want || shown(plain) != want {
				t.Fatalf("round %d: the rows applied cell by cell show another pane", round)
			}
		})
		if !reflect.DeepEqual(direct.ScrollbackWraps, plain.ScrollbackWraps) {
			t.Fatalf("round %d: the wrapped lines differ", round)
		}
		_ = src.Close()
	}
}
