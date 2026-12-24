package input

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func daemonLines(from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, "line %d\r\n", i)
	}
	return b.String()
}

func paneOnDaemon(t *testing.T, daemon vt.Terminal, held int, fetch terminal.HistoryFetch) *terminal.Window {
	t.Helper()
	if _, ok := daemon.ScrollbackBase(); !ok {
		t.Skip("this backend does not number its history")
	}
	client := vt.NewWithScrollback(daemon.Width(), daemon.Height(), 10000)
	t.Cleanup(func() { _ = client.Close() })
	st := snapshot.Capture(daemon, daemon.Width(), daemon.Height(), held, 0)
	if err := snapshot.Apply(client, st); err != nil {
		t.Fatal(err)
	}
	w := &terminal.Window{Terminal: client, Width: daemon.Width() + 2, Height: daemon.Height() + 2}
	w.NoteDaemonHistory(st.ScrollbackBase, st.ScrollbackEpoch, st.ScrollbackNumbered)
	w.SetHistorySource(fetch)
	return w
}

func yankLines(w *terminal.Window, from, to int) *copyModeEffects {
	w.EnterCopyMode()
	w.CopyMode.State = terminal.CopyModeVisualLine
	w.CopyMode.VisualStart = terminal.Position{Y: from}
	w.CopyMode.VisualEnd = terminal.Position{X: w.ContentWidth() - 1, Y: to}
	fx := &copyModeEffects{}
	s := config.Global
	dispatchCopyModeKey(tea.KeyPressMsg{Code: 'y', Text: "y"}, config.ActionCopyModeYank, w, fx, &s)
	return fx
}

// TestCopyReadsTheHistoryThatOnlyTheDaemonHolds copies a selection over lines
// that the client has not read. They were blank in the copy, and nothing said
// so.
//
// Negative control: without loadSelection in dispatchCopyModeKey, the first
// case copies blank lines for line 0 to line 2879.
func TestCopyReadsTheHistoryThatOnlyTheDaemonHolds(t *testing.T) {
	newDaemon := func(t *testing.T, limit, lines int) vt.Terminal {
		d := vt.NewWithScrollback(40, 20, limit)
		t.Cleanup(func() { _ = d.Close() })
		_, _ = d.Write([]byte(daemonLines(0, lines)))
		return d
	}
	source := func(d vt.Terminal) terminal.HistoryFetch {
		return func(before int64, max int) (*snapshot.HistoryPage, error) {
			page, finish := snapshot.CaptureHistoryPage(d, before, max)
			finish()
			return page, nil
		}
	}
	want := func(from, to int) string {
		return strings.TrimSuffix(strings.ReplaceAll(daemonLines(from, to), "\r", ""), "\n")
	}

	t.Run("all of it", func(t *testing.T) {
		d := newDaemon(t, 5000, 3000)
		w := paneOnDaemon(t, d, 100, source(d))
		fx := yankLines(w, 0, w.ScrollbackLen()+d.Height()-1)
		if fx.clipboard != want(0, 3000) {
			t.Fatalf("copied %d lines, %d of them blank, want line 0 to line 2999", strings.Count(fx.clipboard, "\n")+1, strings.Count(fx.clipboard, "\n\n"))
		}
	})

	t.Run("the daemon dropped lines meanwhile", func(t *testing.T) {
		d := newDaemon(t, 2000, 3000)
		w := paneOnDaemon(t, d, 100, source(d))
		_, _ = d.Write([]byte(daemonLines(3000, 3050)))
		first := 3000 - (d.Height() - 1) - 2000
		fx := yankLines(w, 500, 1500)
		if fx.clipboard != want(first+500, first+1501) {
			got := strings.Split(fx.clipboard, "\n")
			t.Fatalf("copied %q to %q, want line %d to line %d", got[0], got[len(got)-1], first+500, first+1500)
		}
	})

	t.Run("the daemon does not answer", func(t *testing.T) {
		d := newDaemon(t, 5000, 3000)
		w := paneOnDaemon(t, d, 100, func(int64, int) (*snapshot.HistoryPage, error) { return nil, errors.New("no answer") })
		fx := yankLines(w, 0, 99)
		last := fx.notifications[len(fx.notifications)-1]
		if last.notyType != "warning" || !strings.Contains(last.message, "100 lines") {
			t.Fatalf("the copy of lines it could not read says %q", last.message)
		}
	})
}
