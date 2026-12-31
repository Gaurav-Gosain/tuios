package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/colorprofile"
)

func TestQuickLookEndDoesNotRestartAPlayingFilm(t *testing.T) {
	prev := theme.ColorProfile()
	theme.SetColorProfile(colorprofile.TrueColor)
	t.Cleanup(func() { theme.SetColorProfile(prev) })
	m := &OS{Width: 120, Height: 40}
	q := &m.quickLook
	q.open = true
	q.res = &quickLookResult{kind: "video", durationMs: 60000}
	if !m.QuickLookPlayPause() || !m.QuickLookLine(true) || !q.playing() || q.play.startMs != 1000 {
		t.Fatal("The film did not continue after a one-second seek.")
	}
	if !m.QuickLookEdge(true) || q.playing() || q.filmWant != 59500 {
		t.Fatal("End did not stop at the last available position.")
	}
	if !m.QuickLookPlayPause() || !q.playing() || q.play.startMs != 0 {
		t.Fatal("The play key did not restart the film.")
	}
}
