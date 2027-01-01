package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/motion"

	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
)

func TestTourChips(t *testing.T) {
	m := tourOS(t)
	m.CurrentWorkspace = 1
	m.Settings.NoWindowMode = false
	for i := range dockButtons {
		m.dockCustomHits = append(m.dockCustomHits, dockCustomHit{Button: i + 1, X1: 20})
	}
	for _, size := range [][2]int{{120, 34}, {80, 24}} {
		m.Width, m.Height = size[0], size[1]
		f := ui.NewFrame(m.Width, m.Height, kitlook.Theme(m.overlayUI()))
		f.Motion = motion.Off
		now := time.Now()
		f.Begin(now)
		kit.Kbd(f, 0, 0, "key")
		style := f.Buf.At(1, 0).Style
		f.End()
		for _, tr := range append(tour.All(), tour.Find("new")) {
			for i, step := range tr.Steps {
				for _, raw := range []string{step.Text, step.Mouse} {
					if raw == "" {
						continue
					}
					text, ok := m.tourText(raw)
					if !ok {
						t.Errorf("Unresolved binding in %s/%s: %q", tr.ID, step.Title, raw)
					}
					s := kit.TourStep{Title: step.Title, Text: text}
					if i == 0 {
						s.Note = tr.Note
					}
					var want []string
					for j, word := range strings.Split(text+" "+s.Note, "`") {
						if j%2 == 1 {
							want = append(want, " "+word+" ")
						}
					}
					targets := []kcell.Rect{{}}
					if step.Target == "pane" || step.Target == "title" {
						targets = []kcell.Rect{{W: m.Width / 2, H: m.Height - 2}, {W: m.Width, H: m.Height - 2}}
					}
					for _, r := range targets {
						s.Target = r
						v := kit.Tour{Steps: []kit.TourStep{s}}
						v.Start(now)
						f.Begin(now)
						v.Draw(f, f.Rect())
						f.End()
						got := tourChips(f, v.Rect(), style)
						if !slices.Equal(got, want) {
							t.Errorf("%s/%s at %v, target %v: chips %q, want %q", tr.ID, step.Title, size, r, got, want)
						}
					}
				}
			}
		}
	}
}

func tourChips(f *ui.Frame, card kcell.Rect, style uint16) []string {
	var got []string

	for y := card.Y; y < card.Y+card.H; y++ {
		for x := card.X; x < card.X+card.W; {
			if f.Buf.At(x, y).Style != style {
				x++
				continue
			}
			var chip strings.Builder
			for x < card.X+card.W && f.Buf.At(x, y).Style == style {
				chip.WriteString(f.Buf.Tab.Text(f.Buf.At(x, y)))
				x++
			}
			got = append(got, chip.String())
		}
	}
	return got
}
