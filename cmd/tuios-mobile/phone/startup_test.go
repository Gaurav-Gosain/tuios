package phone_test

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// TestHomeAtRest checks that a still Home does not keep drawing unseen text.
func TestHomeAtRest(t *testing.T) {
	b := phonetest.New()
	b.Machines = nil
	a := phone.New(b, phone.Hooks{}, onlyTerminals())
	tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{ReduceMotion: true})
	defer tt.Close()
	tt.Advance(220 * time.Millisecond)
	for range 3 {
		tt.Frame()
	}
	if tt.FrameRequested() {
		t.Fatal("a quiet Home keeps asking for frames")
	}
}

// TestHomeBeforeHousekeeping keeps disk work that can wait out of the first frame.
func TestHomeBeforeHousekeeping(t *testing.T) {
	for _, only := range []bool{true, false} {
		b := phonetest.New()
		b.Machines[0].Seen = phonetest.Now
		var reads, writes int
		h := phone.Hooks{Kept: func(k string) []byte {
			if k == "conversations" {
				reads++
			}
			return nil
		}, Keep: func(k string, _ []byte) error {
			if k == "seen" {
				writes++
			}
			return nil
		}}
		a := phone.New(b, h, phone.Settings{OnlyTerminals: only})
		if reads != 0 || writes != 0 {
			t.Errorf("only terminals %t: %d reads of conversations and %d writes of seen before the window", only, reads, writes)
		}
		tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{ReduceMotion: true})
		if reads != 0 || writes != 0 {
			t.Errorf("only terminals %t: %d reads and %d writes during the first frame", only, reads, writes)
		}
		tt.Advance(time.Second)
		tt.Close()
		if writes != 1 || only && reads != 0 || reads > 1 {
			t.Fatalf("only terminals %t: %d reads of conversations and %d writes of seen after Home", only, reads, writes)
		}
	}
}
