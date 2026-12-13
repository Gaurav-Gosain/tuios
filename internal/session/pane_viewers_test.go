package session

import "testing"

// TestReportViewerHoldsTheConnectionsReport: report-viewer registers a viewer
// on a pane without a stream, the way a TML pane-view does, so the Rex bridge
// finds the block that shows the pane. A second call replaces the report and
// the end of the connection drops it.
//
// Negative control: skip sess.addViewer in verbReportViewer. rexShownBlocks
// then holds no block for the pane.
func TestReportViewerHoldsTheConnectionsReport(t *testing.T) {
	d, sess := newTestDaemonSession(t)
	if _, err := sess.AddDaemonWindow("form", nil); err != nil {
		t.Fatalf("AddDaemonWindow: %v", err)
	}
	win := sess.GetState().Windows[0].ID
	cs := &connState{clientID: "viewer"}
	report := func(block string) {
		t.Helper()
		params := map[string]any{"session": sess.Name(), "window": win, "viewer": ViewerReport{RexBlock: block}}
		if _, verr := d.verbReportViewer(cs, mustJSON(params)); verr != nil {
			t.Fatalf("report-viewer: %v", verr)
		}
	}

	report("block:one")
	if got := d.rexShownBlocks()["block:one"]; got.sess != sess || got.window != win {
		t.Fatalf("block:one shows %+v, want the pane %s", got, win)
	}
	report("block:two")
	shown := d.rexShownBlocks()
	if _, ok := shown["block:one"]; ok || shown["block:two"].window != win {
		t.Fatalf("the second report did not replace the first: %v", shown)
	}
	d.dropConnViewer(cs)
	if shown := d.rexShownBlocks(); len(shown) != 0 {
		t.Fatalf("the report outlived its connection: %v", shown)
	}
}

// TestViewerColoursSkipAReportWithout: a viewer that reports no colours, such
// as a TML pane-view, does not wipe the colours an older viewer reported.
func TestViewerColoursSkipAReportWithout(t *testing.T) {
	_, sess := newTestDaemonSession(t)
	sess.addViewer("stream", "w1", ViewerReport{Bg: "#101010", Fg: "#e0e0e0"})
	sess.addViewer("tml", "w2", ViewerReport{RexBlock: "block:x"})
	sess.ptysMu.RLock()
	bg := sess.reportBgHex
	sess.ptysMu.RUnlock()
	if bg != "#101010" {
		t.Fatalf("background is %q, want the stream viewer's #101010", bg)
	}
}
