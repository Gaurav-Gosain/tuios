package input

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestMouseSelectionBeforeEnterWithBusyWriter(t *testing.T) {
	for _, clicks := range []int{1, 2, 3} {
		t.Run(fmt.Sprint(clicks), func(t *testing.T) {
			w := rollingHistory(t)
			cm := w.CopyMode
			off := w.BorderOffset()
			beginMouseSelection(cm, w, off+5, off+2, clicks, &config.Settings{})
			want, _ := takeSelection(cm, w)
			if want == "" {
				t.Fatal("empty selection")
			}
			w.LockIO()
			_, err := w.Terminal.Write([]byte(strings.Repeat("new\r\n", 20)))
			w.RecordScrollAnchor()
			w.ApplyScrollAnchor()
			w.UnlockIO()
			if err != nil {
				t.Fatal(err)
			}
			fx := &copyModeEffects{}
			dispatchCopyModeKey(key("enter"), config.ActionCopyModeExit, w, fx, &config.Settings{})
			if !fx.setClipboard || fx.clipboard != want {
				t.Fatalf("copied %q, want %q", fx.clipboard, want)
			}
		})
	}
}

func TestMouseMotionPastExpiredEnd(t *testing.T) {
	w := rollingHistory(t)
	cm := w.CopyMode
	cm.ScrollOffset, w.ScrollbackOffset = 33, 33
	w.RecordScrollAnchor()
	off := w.BorderOffset()
	HandleCopyModeMouseDrag(cm, w, off, off+6)
	HandleCopyModeMouseMotion(cm, w, off, off+2)
	w.WriteOutput([]byte(strings.Repeat("new\r\n", 20)))
	HandleCopyModeMouseMotion(cm, w, off+2, off+6)
	if got, read := windowSelection(w); got != "" || read != nil || w.HasSelection() {
		t.Fatalf("expired drag copied %q", got)
	}
}

func TestSelectionAcrossScreenSwitch(t *testing.T) {
	w := newCopyModeWindow(t, "switch")
	for _, seq := range []string{"\x1b[?1049h\x1b[Halt", "\x1b[?1049l"} {
		w.CopyMode.CursorY = 0
		dispatchCopyModeKey(key("V"), config.ActionCopyModeSelectLine, w, &copyModeEffects{}, &config.Settings{})
		if got, _ := windowSelection(w); got == "" {
			t.Fatal("empty selection")
		}
		w.WriteOutput([]byte(seq))
		if got, read := windowSelection(w); got != "" || read != nil || w.HasSelection() {
			t.Fatalf("copied from another screen: %q", got)
		}
	}
}

func TestCopyBusyEnterNumberedRows(t *testing.T) {
	w := newCopyModeWindow(t, "busy")
	if _, numbered := w.Terminal.ScrollbackBase(); !numbered {
		t.Skip("this terminal does not number its history rows")
	}
	w.SetScrollbackMaxLines(500)
	w.WriteOutput([]byte(daemonLines(0, 750)))
	from := w.ScrollbackLen() + w.Terminal.Height() - 1 - (750 - 430)
	selectLines(w, from, from+2)
	w.ScrollbackOffset = w.ScrollbackLen() - from
	w.CopyMode.ScrollOffset = w.ScrollbackOffset
	w.RecordScrollAnchor()
	w.LockIO()
	_, err := w.Terminal.Write([]byte(daemonLines(750, 950)))
	w.ApplyScrollAnchor()
	w.UnlockIO()
	if err != nil {
		t.Fatal(err)
	}
	fx := &copyModeEffects{}
	dispatchCopyModeKey(key("enter"), config.ActionCopyModeExit, w, fx, &config.Settings{})
	if want := copiedLines(430, 433); !fx.setClipboard || fx.clipboard != want {
		t.Fatalf("copied %q, want %q", fx.clipboard, want)
	}
}

func TestCopyLocationAcrossResize(t *testing.T) {
	w := newCopyModeWindow(t, "selected")
	w.CopyMode.CursorY = 0
	dispatchCopyModeKey(key("V"), config.ActionCopyModeSelectLine, w, &copyModeEffects{}, &config.Settings{})
	loc := w.CopyLocation()
	if loc == nil || !loc.State.InVisual() {
		t.Fatal("missing selection")
	}
	next := newCopyModeWindow(t, "selected")
	next.Terminal.Resize(w.Terminal.Width()-2, w.Terminal.Height())
	next.RestoreCopyLocation(loc)
	if next.HasSelection() {
		t.Fatal("restored screen selection across a width change")
	}
}
