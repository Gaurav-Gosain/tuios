//go:build linux || darwin || freebsd || openbsd

package hostinput

import (
	"io"
	"os"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestDrawSeparatesQueuedInput(t *testing.T) {
	for _, tc := range []struct{ name, first, rest, want string }{
		{"keys", "ab", "cd", "ab"},
		{"rune", "a\xce", "\xbbcd", "aλ"},
		{"paste", "a" + pasteStart + "b" + pasteEnd[:2], pasteEnd[2:] + "cd", "a" + pasteStart + "b" + pasteEnd},
		{"escape", "a\x1b[", "Acd", "a\x1b[A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			defer w.Close()
			r, err := NewPaused(src, []byte("x"), DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			r.Drawn(Target{Pane: "a"})
			if _, err = w.WriteString(tc.first); err != nil {
				t.Fatal(err)
			}
			r.Drawn(Target{Pane: "b"})
			if _, err = w.WriteString(tc.rest); err != nil {
				t.Fatal(err)
			}
			r.Drawn(Target{Pane: "c"})
			if _, err = w.WriteString("e"); err != nil {
				t.Fatal(err)
			}
			r.Resume()
			if err = r.File().SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			read := func(want string) {
				t.Helper()
				b := make([]byte, len(want))
				if _, err := io.ReadFull(r.File(), b); err != nil || string(b) != want {
					t.Fatalf("got %q, want %q: %v", b, want, err)
				}
			}
			mark := func(want string) {
				t.Helper()
				b := make([]byte, len("\x1b[?71000001;0$y"))
				if _, err := io.ReadFull(r.File(), b); err != nil {
					t.Fatal(err)
				}
				var dec uv.EventDecoder
				_, ev := dec.Decode(b)
				rep, ok := ev.(uv.ModeReportEvent)
				if !ok {
					t.Fatalf("expected a report, got %q", b)
				}
				if next := r.TakeTarget(rep.Mode.Mode()); next == nil || next.Pane != want {
					t.Fatalf("target %v, want %q", next, want)
				}
			}
			read("x" + tc.want)
			mark("b")
			read("cd")
			mark("c")
			read("e")
		})
	}
}
