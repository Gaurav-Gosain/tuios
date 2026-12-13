package tuie2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// tuios pane-view on a TML window draws the surface, as an attached client
// does, instead of streaming the placeholder the window's pane runs. That is
// what a Rex block shows for a TML pane.
//
// How this could pass wrongly, written down first:
//   - The placeholder names the surface too. The test waits for text only
//     the document's state makes, and fails on the placeholder's line.
//   - A key could reach the placeholder and not the surface. The emit is
//     read from the daemon's tml events, which only tml-input makes.
//   - The patch could show because the view read the whole surface again
//     at start. The test patches after the first draw.
func TestPaneViewDrawsATMLSurface(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "e2e-pv-tml"
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create the session: %v: %s", err, out)
	}
	events := subscribeLines(t, base, "-s", sess, "--types", "tml-event")

	doc := writeTMLDoc(t, base, "pv.tml", `<tml version="1" title="PV"><state>{"n": 1}</state><col>
  <text>PV-N-{state.n * 6}</text>
  <button key="e" on-press="emit('pv-hello')">Hello</button>
</col></tml>`)
	out, err := tuiosCLI(t, base, "tml", "show", doc, "--pane", "--json", "-s", sess)
	if err != nil {
		t.Fatalf("tuios tml show --pane: %v\n%s", err, out)
	}
	var opened struct {
		Surface  string `json:"surface"`
		WindowID string `json:"window_id"`
	}
	if err := json.Unmarshal([]byte(out), &opened); err != nil || opened.Surface == "" || opened.WindowID == "" {
		t.Fatalf("tuios tml show --pane printed %q (%v)", out, err)
	}

	view := startIn(t, base, startOpts{cols: 80, rows: 20, animations: true,
		args: []string{"pane-view", "-s", sess, "-w", opened.WindowID}})
	if err := view.WaitForText("PV-N-6", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: pane-view never drew the surface: %v\n%s", err, view.Snapshot())
	}
	if snap := view.Snapshot(); strings.Contains(snap, "cannot draw") || strings.Contains(snap, "Input is off") {
		t.Fatalf("ASSERTION: pane-view shows the placeholder, or takes no input:\n%s", snap)
	}

	if err := view.SendKeys("e"); err != nil {
		t.Fatalf("send e: %v", err)
	}
	waitTextOf(t, "the button's emit reaching the daemon", uiTimeout,
		func() string { return strings.Join(events(), "\n") },
		func(s string) bool { return strings.Contains(s, `"pv-hello"`) })

	if out, err := tuiosCLI(t, base, "tml", "patch", opened.Surface, `[{"op":"replace","path":"/n","value":7}]`); err != nil {
		t.Fatalf("tml patch: %v\n%s", err, out)
	}
	if err := view.WaitForText("PV-N-42", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: pane-view did not follow a patch: %v\n%s", err, view.Snapshot())
	}

	if out, err := tuiosCLI(t, base, "tml", "close", opened.Surface); err != nil {
		t.Fatalf("tml close: %v\n%s", err, out)
	}
	if code := waitExit(t, view, "after tml close"); code != 3 {
		t.Fatalf("ASSERTION: pane-view exited %d when the surface closed, want 3 as when a pane's window closes", code)
	}
}
