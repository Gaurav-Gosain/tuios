package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/colorprofile"
)

func TestQuickLookGIFHonorsTheFirstFrameDelay(t *testing.T) {
	prev := theme.ColorProfile()
	theme.SetColorProfile(colorprofile.TrueColor)
	t.Cleanup(func() { theme.SetColorProfile(prev) })
	m := &OS{Width: 120, Height: 40}
	target := quickLookTarget{host: "build", path: "/slow.gif", name: "slow.gif"}
	still := &composer.Image{Width: 4, Height: 4}
	m.quickLook = quickLookState{open: true, free: true, target: target, pageWant: 1, res: &quickLookResult{target: target, kind: "image", page: 1, pages: 2, img: still}}
	m.transfers.call = func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "file-preview" || params["frame_from"] != 0 || params["frames"] != 2 {
			t.Fatalf("The request omitted the first frame. Got %v.", params)
		}
		return json.Marshal(map[string]any{"frames": []string{}})
	}
	if !m.QuickLookPlayPause() || !m.quickLookPlayVisible() {
		t.Fatal("The preview did not start playback.")
	}
	p := m.quickLook.play
	cmd := m.quickLookPlayAfter()
	if cmd == nil || p.ticking {
		t.Fatal("Playback started the clock before reading the first delay.")
	}
	reply := cmd().(quickLookPlayMsg)
	reply.frames = []*composer.Image{still, still}
	reply.delays = []int{2000, 500}
	m.applyQuickLookPlay(reply)
	if m.quickLookPlayAfter() == nil || !p.ticking || m.quickLookPlayDelay(p) != 2*time.Second {
		t.Fatal("Playback lost the two-second delay.")
	}
	p.at = 1
	if m.quickLookPlayDelay(p) != 500*time.Millisecond {
		t.Fatal("Playback lost the second delay.")
	}
}
