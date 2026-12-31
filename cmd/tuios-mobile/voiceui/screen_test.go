package voiceui

import (
	"math"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

func TestSignal(t *testing.T) {
	var pcm [320]float32
	var m Meter
	for _, freq := range []float64{125, 250} {
		for i := range pcm {
			pcm[i] = .15 * float32(math.Sin(2*math.Pi*float64(i)*freq/16000))
		}
		for range 15 {
			m.Feed(pcm[:])
		}
	}
	if m.History[0].Pitch <= m.History[15].Pitch+.25 {
		t.Fatal("Pitch did not rise")
	}
	clear(pcm[:])
	for range 15 {
		m.Feed(pcm[:])
	}
	if m.History[0].Power > .001 || m.History[15].Power < .3 {
		t.Fatal("Unexpected level")
	}
}

func TestVoiceControls(t *testing.T) {
	for i := range Names {
		for _, dark := range []bool{false, true} {
			for _, size := range [][2]float32{{320, 568}, {800, 1100}, {1024, 600}} {
				f := Frame{Stage: Listening, Text: voice.Text{Settled: "Run tests.", Open: " Then check the diff."}}
				hit := 0
				v := Screen{Recipient: "Atlas", Design: i, Value: ui.NewSignal(f), Stop: func() { hit++ }, Cancel: func() {}, Send: func() {}}
				tt := ui.NewTesterWith(v.View, size[0], size[1], ui.TesterOptions{Dark: dark, ReduceMotion: true})
				for _, name := range []string{"Cancel", "Finish dictation", "Send message"} {
					b, ok := tt.AccessByRole(ui.RoleButton, name)
					if !ok || b.Bounds.W < 48 || b.Bounds.H < 48 {
						t.Fatalf("Missing %s: %+v", name, b)
					}
				}
				tt.ClickAt(ui.Point{X: size[0] / 2, Y: size[1] - 67})
				if hit != 1 {
					t.Errorf("Stop missed at %v", size)
				}
				tt.Close()
			}
		}
	}
}
