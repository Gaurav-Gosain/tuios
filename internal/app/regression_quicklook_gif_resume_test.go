package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/colorprofile"
)

func TestQuickLookResumesAtTheSelectedGIFFrame(t *testing.T) {
	prev := theme.ColorProfile()
	theme.SetColorProfile(colorprofile.TrueColor)
	t.Cleanup(func() { theme.SetColorProfile(prev) })
	m := &OS{Width: 120, Height: 40}
	target := quickLookTarget{host: "build", path: "/long.gif", name: "long.gif"}
	still := &composer.Image{Width: 4, Height: 4}
	q := &m.quickLook
	q.open, q.target, q.pageWant = true, target, 1
	q.res = &quickLookResult{target: target, kind: "image", page: 1, pages: 48, img: still}
	for range 2 {
		if !m.QuickLookPlayPause() {
			t.Fatal("The GIF did not take the key.")
		}
	}
	if q.playing() {
		t.Fatal("The GIF did not pause.")
	}
	p := q.play
	for i := range quickLookPlayGIFRun {
		p.frames[i] = still
	}
	start := -1
	m.transfers.call = func(_ string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		if params["page"] == 48 {
			return json.Marshal(map[string]any{"kind": "image", "page": 48})
		}
		start = params["frame_from"].(int)
		return json.Marshal(map[string]any{"frames": []string{}})
	}
	m.QuickLookEdge(true)
	msg := m.quickLookPageRead()().(quickLookPageMsg)
	msg.res.img = still
	m.applyQuickLookPage(msg)
	if q.res.page != 48 || !m.QuickLookPlayPause() || !q.playing() {
		t.Fatal("Quick Look did not resume from the last page.")
	}
	m.quickLookPlayRead()()
	if start != 47 || p.at != 47 {
		t.Fatalf("Playback resumed at index %d and requested index %d. Expected 47.", p.at, start)
	}
	m.QuickLookPlayPause()
	m.quickLookPageTo(3)
	if m.quickLookPageRead() != nil || p.at != 2 || q.res.page != 3 {
		t.Fatal("The player lost the selected cached frame.")
	}
}
