package snapshot_test

import (
	"bytes"
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func TestBusyOptApplyScreenDirectLiveRows(t *testing.T) {
	rng := rand.New(rand.NewSource(2026))
	w, h := 55, 24
	src := vt.NewEmulator(w, h)
	live := vt.NewEmulator(w, h)

	wides := []string{"中", "文", "🚀", "日"}
	for frame := range 40 {
		var b bytes.Buffer
		switch frame % 5 {
		case 0:
			for range 30 {
				fmt.Fprintf(&b, "\x1b[32m[%04d]\x1b[0m \x1b[38;2;%d;%d;%dmcolored-ascii-run   tail\x1b[0m\r\n",
					frame, rng.Intn(256), rng.Intn(256), rng.Intn(256))
			}
		case 1:
			b.WriteString("\x1b[2J\x1b[H")
			for r := 1; r <= h; r++ {
				if r%3 == 0 {
					fmt.Fprintf(&b, "\x1b[%d;1Hshort-%d", r, r)
				}
			}
		case 2:
			b.WriteString("\x1b[H")
			for r := 1; r <= h; r++ {
				fmt.Fprintf(&b, "\x1b[%d;1H\x1b[48;5;%dm", r, rng.Intn(256))
				for range 12 {
					if rng.Intn(2) == 0 {
						b.WriteString(wides[rng.Intn(len(wides))])
					} else {
						b.WriteByte(byte('a' + rng.Intn(26)))
					}
				}
				fmt.Fprintf(&b, "\x1b]8;;https://example.com/%d\x07lnk\x1b]8;;\x07\x1b[0m\x1b[K", r)
			}
		case 3:
			b.WriteString("\x1b[H")
			for r := 1; r <= h; r++ {
				fmt.Fprintf(&b, "\x1b[%d;1H\x1b[%dmplain-overwrite-row-%02d-frame-%02d\x1b[0m\x1b[K",
					r, 31+rng.Intn(7), r, frame)
			}
		default:
			w = 40 + rng.Intn(30)
			h = 12 + rng.Intn(16)
			src.Resize(w, h)
			if frame%10 == 4 {
				b.WriteString("\x1b[?1049h\x1b[2J\x1b[Halt-screen-frame")
			} else {
				b.WriteString("\x1b[?1049l\x1b[Hmain-screen-back\r\n")
			}
		}
		_, _ = src.Write(b.Bytes())

		state, finish := snapshot.CapturePacked(src, src.Width(), src.Height(), -1, 0)
		finish()

		if err := snapshot.Apply(live, state); err != nil {
			t.Fatalf("frame %d apply live: %v", frame, err)
		}
		fresh := vt.NewEmulator(state.Width, state.Height)
		if err := snapshot.Apply(fresh, state); err != nil {
			t.Fatalf("frame %d apply fresh: %v", frame, err)
		}

		if live.Width() != fresh.Width() || live.Height() != fresh.Height() {
			t.Fatalf("frame %d size mismatch: live=%dx%d fresh=%dx%d",
				frame, live.Width(), live.Height(), fresh.Width(), fresh.Height())
		}
		if live.CursorPosition() != fresh.CursorPosition() || live.IsAltScreen() != fresh.IsAltScreen() {
			t.Fatalf("frame %d cursor/alt mismatch", frame)
		}
		for y := range fresh.Height() {
			for x := range fresh.Width() {
				var lc, fc uv.Cell
				if c := live.CellAt(x, y); c != nil {
					lc = *c
				}
				if c := fresh.CellAt(x, y); c != nil {
					fc = *c
				}
				if !reflect.DeepEqual(lc, fc) {
					t.Fatalf("frame %d cell (%d,%d) live=%+v fresh=%+v", frame, x, y, lc, fc)
				}
			}
		}
	}
}
