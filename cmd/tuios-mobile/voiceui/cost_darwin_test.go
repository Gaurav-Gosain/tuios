package voiceui

import (
	"math"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

func processCPU(t *testing.T) time.Duration {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		t.Fatal(err)
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}

func TestDrawingCost(t *testing.T) {
	if os.Getenv("TUIOS_VOICE_COST") == "" {
		t.Skip("Set TUIOS_VOICE_COST to measure drawing.")
	}
	for i, name := range Names {
		f := Frame{Stage: Listening, Text: voice.Text{Settled: "Open main.go", Open: " and check the goroutine."}}
		v := Screen{Design: i, Recipient: "reader", Value: ui.NewSignal(f)}
		tt := ui.NewTesterWith(v.View, 360, 760, ui.TesterOptions{Dark: true})
		var meters [300]Meter
		var m Meter
		for j := range meters {
			power := float32(.45 + .4*math.Sin(float64(j)*.18))
			copy(m.History[1:], m.History[:])
			m.History[0] = sample{Power: power, Pitch: .6}
			m.Seconds = float32(j) / 60
			meters[j] = m
		}
		tt.Image()
		start := processCPU(t)
		for _, meter := range meters {
			f.Meter = meter
			v.Value.Set(f)
			tt.Advance(time.Second/60 - 16*time.Millisecond)
			tt.Image()
		}
		elapsed := processCPU(t) - start
		t.Logf("%s: %.3f CPU ms/frame, %.2f%% of one core at 60 fps", name, float64(elapsed)/3e8, 100*elapsed.Seconds()/5)
		tt.Close()
	}
}
