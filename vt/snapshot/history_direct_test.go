package snapshot

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
	"tuios.dev/vt/internal/snapbridge"
)

// TestHistoryStateMatchesTheCellPath saves random panes with the direct row
// packer and cell by cell. The two states hold the same cells and flags, also
// with a sixel image in the history and with fewer lines than were read.
func TestHistoryStateMatchesTheCellPath(t *testing.T) {
	rng := rand.New(rand.NewPCG(21, 22))
	images := 0
	for round := range 150 {
		w, h := 5+rng.IntN(60), 2+rng.IntN(12)
		src := vt.NewEmulator(w, h)
		text := randomPaneText(rng, round%3 == 0)
		if round%5 == 0 {
			text = "\x1b[41m" + vt.SixelMarker(uint32(1+round), 0, 1) + "\x1b[0m x\r\n" + strings.Repeat("\r\n", h) + text
		}
		_, _ = src.Write([]byte(text))
		lines := src.ScrollbackLen()
		for _, keep := range []int{lines, lines / 2, 0} {
			direct := CaptureHistory(src, 1000).State(keep)
			var plain *State
			withoutDirectRows(t, func() { plain = CaptureHistory(src, 1000).State(keep) })
			if strings.Contains(string(direct.PackedScrollback), vt.SixelMarkerLead) {
				t.Fatalf("round %d: the saved history holds an image cell", round)
			}
			for _, st := range []*State{direct, plain} {
				if err := st.Unpack(); err != nil {
					t.Fatal(err)
				}
			}
			if !reflect.DeepEqual(direct, plain) {
				t.Fatalf("round %d, %d of %d lines: the direct rows save another history", round, keep, lines)
			}
		}
		raw, _, _, _ := snapbridge.PackScrollback(src.CopyScrollback(0, lines), func(uv.Style, uv.Link) uint32 { return 0 })
		if strings.Contains(string(raw), vt.SixelMarkerLead) {
			images++
		}
		_ = src.Close()
	}
	if images == 0 {
		t.Fatal("no round had an image in its history")
	}
}
