package snapshot

import (
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
)

// TestASnapshotCannotWriteToTheTerminal: a snapshot comes from another machine
// over a link, and a client draws its cells as they are. A cell, a link or an
// open cluster with a control character in it is dropped, and the rest of the
// screen stays. A good link stays as this emulator keeps one: libghostty gives
// back the address of a link and not its parameters.
func TestASnapshotCannotWriteToTheTerminal(t *testing.T) {
	written := vt.New(6, 1)
	_, _ = written.Write([]byte("\x1b]8;id=1;https://e.test/ok\x07x"))
	good := written.CellAt(0, 0).Link
	if good.URL != "https://e.test/ok" {
		t.Fatalf("a written link reads back as %+v", good)
	}
	for name, text := range map[string]string{
		"escape": "\x1b]52;c;ZXZpbA==\x07", "C1": "x\u009b2J", "DEL": "\x7f", "a bare byte": "x\x9b",
	} {
		t.Run(name, func(t *testing.T) {
			row := []CellState{
				{Content: "a", Width: 1},
				{Content: text, Width: 1},
				{Content: "b", Width: 1, StyleState: StyleState{LinkURL: "https://e.test/" + text}},
				{Content: "c", Width: 1, StyleState: StyleState{LinkURL: "https://e.test/", LinkParams: "id=" + text}},
				{Content: "é", Width: 1, StyleState: StyleState{LinkURL: "https://e.test/ok", LinkParams: "id=1"}},
			}
			state := &State{
				Width: 6, Height: 1, Screen: [][]CellState{row}, Scrollback: [][]CellState{row}, ScrollbackLen: 1,
				LastPrinted: text, LastPrintedKnown: true, CursorX: 5,
				OpenCluster: &OpenClusterState{Text: text, X: 5, Width: 1, Left: 5, Right: 6},
			}
			term := vt.NewWithScrollback(6, 1, 10)
			if err := Apply(term, state); err != nil {
				t.Fatal(err)
			}
			_, _ = term.Write([]byte("\u0301\x1b[1b"))
			screen := uv.Line{}
			for x := range 6 {
				if c := term.CellAt(x, 0); c != nil {
					screen = append(screen, *c)
				}
			}
			for what, line := range map[string]uv.Line{"history": term.ScrollbackLine(0), "screen": screen} {
				read := ""
				for _, c := range line {
					read += c.Content
					if holdsControl(c.Content) || holdsControl(c.Link.URL) || holdsControl(c.Link.Params) {
						t.Errorf("the %s has a raw cell: %q", what, c.Content+c.Link.URL+c.Link.Params)
					}
				}
				if !strings.HasPrefix(read, "a bcé") {
					t.Errorf("the %s lost its text: %q", what, read)
				}
				if line[4].Link != good {
					t.Errorf("the %s lost a good link: %+v", what, line[4].Link)
				}
			}
		})
	}
}
