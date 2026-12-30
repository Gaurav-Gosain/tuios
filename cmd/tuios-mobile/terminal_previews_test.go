package main

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type cardLink struct {
	*phonetest.Backend
	link *dc.Remote
}

func (b *cardLink) Call(m, verb string, params map[string]any, out any) error {
	if verb == "capture-pane" {
		return b.link.Call(verb, params, out)
	}
	return b.Backend.Call(m, verb, params, out)
}

type cardCost struct{ requests, sent, received int }

func (d *fakeDaemon) cost() cardCost {
	d.mu.Lock()
	defer d.mu.Unlock()
	return cardCost{d.captures, d.sent, d.received}
}

// TestTerminalPreviewTraffic measures one minute on Home and one on another tab over a simulated link.
func TestTerminalPreviewTraffic(t *testing.T) {
	for _, tc := range []struct {
		name    string
		w, h    float32
		preview bool
		cards   int
	}{
		{"phone", 393, 852, false, 0}, {"phone-preview", 393, 852, true, 1}, {"tablet", 1376, 1032, false, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			link := &fakeDaemon{}
			remote := dc.NewRemote(link, "test")
			defer remote.Close()
			b := &cardLink{phonetest.New(), remote}
			a := phone.New(b, phone.Hooks{}, phone.Settings{OnlyTerminals: true, PhonePreview: tc.preview})
			tt := ui.NewTesterWith(a.View, tc.w, tc.h, ui.TesterOptions{Dark: true})
			defer tt.Close()
			for tick := 0; tick < 12; tick++ {
				if tick == 0 {
					tt.Advance(100 * time.Millisecond)
				} else {
					tt.Advance(5 * time.Second)
				}
				want := (tick + 1) * tc.cards
				end := time.Now().Add(2 * time.Second)
				for link.cost().requests < want && time.Now().Before(end) {
					time.Sleep(time.Millisecond)
					tt.Advance(0)
				}
				if link.cost().requests != want {
					t.Fatalf("tick %d, %v", tick, link.cost())
				}
				time.Sleep(2 * time.Millisecond)
				tt.Advance(100 * time.Millisecond)
			}
			tt.Advance(3700 * time.Millisecond)
			on := link.cost()
			a.SetTab(phone.TabMore)
			tt.Advance(time.Minute)
			time.Sleep(3 * liveDelay)
			end := link.cost()
			off := cardCost{end.requests - on.requests, end.sent - on.sent, end.received - on.received}
			t.Logf("60 s on Home %+v, 60 s on More %+v", on, off)
			if on.requests != 12*tc.cards || link.cost() != on || off != (cardCost{}) {
				t.Fatalf("unexpected traffic %+v", link.cost())
			}
		})
	}
}
