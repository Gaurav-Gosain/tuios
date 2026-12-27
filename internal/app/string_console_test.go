package app

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/handover"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
)

func TestStringConsoleFirstFrame(t *testing.T) {
	for _, prefix := range []string{ansi.ResetModifyOtherKeys, ansi.ResetModifyOtherKeys + ansi.PopKittyKeyboard(1)} {
		t.Run("prefix", func(t *testing.T) {
			var out bytes.Buffer
			w := NewPostRenderWriter(&out)
			drawn := 0
			w.handed = &termio.Handed{Clear: []byte("clear"), Drawn: func() { drawn++ }}
			write := func(s string) {
				t.Helper()
				if n, err := w.Write([]byte(s)); err != nil || n != len(s) {
					t.Fatalf("wrote %d of %d bytes: %v", n, len(s), err)
				}
			}
			write("startup")
			w.WriteOutside([]byte("picture"))
			if out.Len() != 0 || drawn != 0 {
				t.Fatalf("wrote %q and acknowledged %d times before the window opened", out.String(), drawn)
			}
			write(prefix + ansi.SetModeAltScreenSaveCursor + ansi.PushKittyKeyboard(5) + "body")
			want := ansi.PopKittyKeyboard(1) + "clear" + ansi.PushKittyKeyboard(5) + "bodypicture"
			if !strings.Contains(out.String(), want) || strings.Contains(out.String(), ansi.SetModeAltScreenSaveCursor) || strings.Count(out.String(), ansi.PopKittyKeyboard(1)) != 1 || drawn != 1 {
				t.Fatalf("first frame %q, acknowledgments %d", out.String(), drawn)
			}
			out.Reset()
			write(ansi.ResetModeAltScreenSaveCursor)
			if !strings.Contains(out.String(), ansi.ResetModeAltScreenSaveCursor) || drawn != 1 {
				t.Fatalf("exit %q, acknowledgments %d", out.String(), drawn)
			}
		})
	}
}

func TestStringConsoleMapsOnlyRendererNewlines(t *testing.T) {
	w, read := writerToFile(t)
	w.mapNewline = true
	w.QueuePostRender([]byte("graphic\ndata"))
	const frame = "line\nnext"
	if n, err := w.Output().Write([]byte(frame)); err != nil || n != len(frame) {
		t.Fatalf("wrote %d bytes: %v", n, err)
	}
	if got := read(); !strings.Contains(got, "line\r\nnextgraphic\ndata") {
		t.Fatalf("wrote %q", got)
	}
}

// The input drain report starts a swap immediately. The timer set when
// input paused can still arrive before a slow replacement draws.
func TestFollowDrainTimerDuringSwap(t *testing.T) {
	m := newTestOS(newTestWindow(t, "shell", 60, 14))
	m.SessionName = "work"
	f := &pendingFollow{catchUp: true, paused: true, gen: 1}
	m.follow = f
	m.inputDrained = true
	m.swap = handover.NewSwap()
	if cmd := m.handleFollowTick(followTickMsg{gen: f.gen}); cmd != nil || m.follow != f || !f.paused || m.UpgradeExec != nil {
		t.Fatal("the drain timer started another upgrade")
	}
}
