package main

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type cardLink struct {
	*phonetest.Backend
	link    *dc.Remote
	plain   bool
	replies chan error
	// Remote serves one call at a time. Queue callers on a channel so
	// synctest can advance the link clock while the other cards wait.
	turn chan struct{}
}

func (b *cardLink) Call(m, verb string, params map[string]any, out any) error {
	if verb == "capture-pane" {
		if b.plain {
			delete(params, "styled")
		}
		b.turn <- struct{}{}
		err := b.link.Call(verb, params, out)
		<-b.turn
		b.replies <- err
		return err
	}
	return b.Backend.Call(m, verb, params, out)
}

type cardCost struct{ requests, sent, received int }

func (d *fakeDaemon) cost() cardCost {
	d.mu.Lock()
	defer d.mu.Unlock()
	return cardCost{d.captures, d.sent, d.received}
}

func previewMarker(n int) string { return fmt.Sprintf("$ #%03d ", n) }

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
		test := func(t *testing.T) {
			measure := func(plain bool) cardCost {
				link := &fakeDaemon{}
				remote := dc.NewRemote(link, "test")
				defer remote.Close()
				b := &cardLink{phonetest.New(), remote, plain, make(chan error, 8), make(chan struct{}, 1)}
				a := phone.New(b, phone.Hooks{}, phone.Settings{OnlyTerminals: true, PhonePreview: tc.preview})
				tt := ui.NewTesterWith(a.View, tc.w, tc.h, ui.TesterOptions{Dark: true})
				defer tt.Close()
				start := tt.Now()
				tt.Advance(100 * time.Millisecond)
				for tick := range 12 {
					if tick > 0 {
						tt.Advance(5 * time.Second)
					}
					for range tc.cards {
						select {
						case err := <-b.replies:
							if err != nil {
								t.Fatal(err)
							}
						case <-time.After(5 * time.Second):
							t.Fatalf("tick %d: %+v", tick, link.cost())
						}
					}
					synctest.Wait()
					tt.Frame()
					for i := range tc.cards {
						marker := previewMarker(tick*tc.cards + i + 1)
						if !tt.HasText(marker) {
							t.Fatalf("tick %d: missing %q: %q", tick, marker, tt.Texts())
						}
					}
				}
				left := time.Minute - tt.Now().Sub(start)
				if left < 0 {
					t.Fatalf("the last preview arrived %v past the minute", -left)
				}
				tt.Advance(left)
				on := link.cost()
				a.SetTab(phone.TabMore)
				tt.Advance(time.Minute)
				select {
				case <-b.replies:
					t.Fatal("a preview arrived off Home")
				case <-time.After(3 * liveDelay):
				}
				end := link.cost()
				off := cardCost{end.requests - on.requests, end.sent - on.sent, end.received - on.received}
				t.Logf("plain=%t 60 s on Home %+v, 60 s on More %+v", plain, on, off)
				if on.requests != 12*tc.cards || link.cost() != on || off != (cardCost{}) {
					t.Fatalf("unexpected traffic %+v", link.cost())
				}
				return on
			}
			for range 2 {
				plain, styled := measure(true), measure(false)
				sent, received := styled.sent-plain.sent, styled.received-plain.received
				t.Logf("styled minus plain: sent=%d received=%d total=%d", sent, received, sent+received)
				if plain.requests != styled.requests || sent != len(`,"styled":true`)*plain.requests || tc.cards > 0 && received <= 0 {
					t.Fatal(plain, styled)
				}
			}
		}
		t.Run(tc.name, func(t *testing.T) { synctest.Test(t, test) })
	}
}
