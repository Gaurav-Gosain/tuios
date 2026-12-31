package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	kcell "tuios.dev/cell"
)

// TestFilesSelectedRowHasOneGround holds the selected row of the Files page to
// one color. The name was drawn as the row of a list without the keyboard, so
// the band changed color where the git column starts.
func TestFilesSelectedRowHasOneGround(t *testing.T) {
	m := filesPageModel(110, 24)
	m.transfers.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage(`{"dir":"/work","total":2,"entries":[{"name":"beds","kind":"dir"},{"name":"water.go","kind":"file","size":5}]}`), nil
	}
	m.HandleFilesList(filesPageReply(t, m.filesRead("/work", "")))
	view, _, _, _ := m.renderFilesView()
	c := newFrameCanvas(kcell.NewTable(), nil, 110, 1)
	for _, line := range strings.Split(view, "\n") {
		if !strings.Contains(line, "beds") {
			continue
		}
		c.Parse(0, 0, line, 0)
		want := c.Tab.StyleOf(c.At(0, 0).Style).Bg
		if want.IsDefault() {
			t.Fatalf("the selected row has no ground: %q", line)
		}
		for x := range 110 {
			if got := c.Tab.StyleOf(c.At(x, 0).Style).Bg; got != want {
				t.Fatalf("column %d of the selected row is on %v, and the row starts on %v", x, got, want)
			}
		}
		return
	}
	t.Fatalf("no row for beds:\n%s", view)
}
