package input

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

func wrappedPane(t *testing.T, width, height int, text string) *terminal.Window {
	t.Helper()
	em := vt.NewEmulator(width, height)
	t.Cleanup(func() { _ = em.Close() })
	if _, err := em.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	w := &terminal.Window{Terminal: em, Width: width + 2, Height: height + 2}
	w.EnterCopyMode()
	return w
}

func TestWrappedSelectionModel(t *testing.T) {
	rng := rand.New(rand.NewPCG(43, 63))
	for i := range 100 {
		var word strings.Builder
		letters := []string{"a", "ב", "م", "界", "字", "e\u0301", "7"}
		for range 15 + rng.IntN(24) {
			word.WriteString(letters[rng.IntN(len(letters))])
		}
		line := "go " + word.String() + " 🙂🚀"
		w := wrappedPane(t, 9+rng.IntN(7), 3, "before\r\n"+line+"\r\nafter")
		cm := w.CopyMode
		off := w.BorderOffset()
		for _, clicks := range []int{2, 3, 1} {
			cm.ScrollOffset = w.ScrollbackLen() - 1
			w.ScrollbackOffset = cm.ScrollOffset
			w.RecordScrollAnchor()
			want := line
			if clicks == 2 {
				want = word.String()
			}
			beginMouseSelection(cm, w, off+3, off, clicks, &config.Global)
			if clicks == 1 {
				want = strings.TrimPrefix(line, "go ")
				cm.ScrollOffset, w.ScrollbackOffset = 0, 0
				w.RecordScrollAnchor()
				HandleCopyModeMouseMotion(cm, w, off+w.LastContentCol(), off+1)
			}
			fx := &copyModeEffects{}
			dispatchCopyModeKey(key("enter"), config.ActionCopyModeExit, w, fx, &config.Global)
			if !fx.setClipboard || fx.clipboard != want {
				t.Fatalf("case %d, %d clicks: copied %q, want %q", i, clicks, fx.clipboard, want)
			}
		}
	}
}

func TestIndependentSelectionsOnOnePane(t *testing.T) {
	d := newDaemonPane(t, 500, 250)
	_, a := paneOnDaemon(t, d, 10, pagesOf(d))
	_, b := paneOnDaemon(t, d, 20, pagesOf(d))
	selectLines(a, 25, 26)
	selectLines(b, 227, 235)
	for _, w := range []*terminal.Window{a, b} {
		w.RecordScrollAnchor()
	}
	for _, tc := range []struct {
		w          *terminal.Window
		start, end int
	}{{a, 25, 27}, {b, 227, 236}, {a, 25, 27}} {
		got, read := windowSelection(tc.w)
		if read != nil {
			var err error
			got, err = read.Text(t.Context())
			if err != nil {
				t.Fatal(err)
			}
		}
		if got != copiedLines(tc.start, tc.end) {
			t.Fatalf("client at %d copied %q", tc.start, got)
		}
	}
}

func TestCopyAcrossReflow(t *testing.T) {
	w := wrappedPane(t, 20, 6, "before\r\nabcdefghijklmno\r\nafter")
	cm := w.CopyMode
	cm.CursorY = 1
	dispatchCopyModeKey(key("V"), config.ActionCopyModeSelectLine, w, &copyModeEffects{}, &config.Global)
	w.Resize(10, 8)
	if got, read := windowSelection(w); read != nil || got != "abcdefghijklmno" && (w.HasSelection() || got != "") {
		t.Fatalf("resize substituted %q", got)
	}
}

func TestWrappedWordFromLastRow(t *testing.T) {
	const word = "abc界xy字אבc"
	w := wrappedPane(t, 8, 4, "one "+word+" end")
	cm := w.CopyMode
	off := w.BorderOffset()
	beginMouseSelection(cm, w, off, off+2, 2, &config.Global)
	if got, _ := windowSelection(w); got != word {
		t.Fatalf("copied %q, want %q", got, word)
	}
}

func TestHistorySelectionSurvivesWiderPane(t *testing.T) {
	w := wrappedPane(t, 20, 6, daemonLines(0, 40))
	w.CopyMode.ScrollOffset, w.ScrollbackOffset = w.ScrollbackLen(), w.ScrollbackLen()
	w.CopyMode.CursorY = 0
	w.RecordScrollAnchor()
	dispatchCopyModeKey(key("V"), config.ActionCopyModeSelectLine, w, &copyModeEffects{}, &config.Global)
	w.Resize(42, 8)
	if got, _ := windowSelection(w); got != "line 0" {
		t.Fatalf("wider pane copied %q", got)
	}
}
