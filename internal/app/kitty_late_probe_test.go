package app

import (
	"io"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"
)

// TestLateKittyAnswerSurvivesAnEarlyDA1: the startup probe gave up on both
// DA1 and the kitty question, so the host's DA1 answer to it is still on the
// way when the late kitty question goes out. That DA1 can land before the
// kitty answer. Graphics come on all the same. Only the DA1 that answers the
// late question ends the wait, and a kitty answer after it is ignored.
func TestLateKittyAnswerSurvivesAnEarlyDA1(t *testing.T) {
	boot := func(t *testing.T) *OS {
		t.Helper()
		caps := &HostCapabilities{}
		ProbeTerminal(caps, io.Discard, func(time.Duration, func(string) bool) string { return "" })
		if !caps.KittyLate {
			t.Fatal("a probe with no answer did not wait for a late kitty answer")
		}
		m := &OS{Caps: caps}
		if m.sixelProbe() == nil {
			t.Fatal("the late kitty question was not sent")
		}
		return m
	}
	ok := uv.KittyGraphicsEvent{Options: kitty.Options{ID: 1}, Payload: []byte("OK")}
	da1 := uv.PrimaryDeviceAttributesEvent{62, 22}

	t.Run("startup DA1 before the kitty answer", func(t *testing.T) {
		m := boot(t)
		m.handleLateKittyProbe(da1)
		m.handleLateKittyProbe(ok)
		if !m.hostCaps().KittyGraphics {
			t.Fatal("kitty graphics stayed off: the startup DA1 ended the wait before the kitty answer came")
		}
	})
	t.Run("both DA1 answers and no kitty answer", func(t *testing.T) {
		m := boot(t)
		m.handleLateKittyProbe(da1)
		m.handleLateKittyProbe(da1)
		if m.hostCaps().KittyLate {
			t.Fatal("the wait did not end with the DA1 that answers the late question")
		}
		m.handleLateKittyProbe(ok)
		if m.hostCaps().KittyGraphics {
			t.Fatal("a kitty answer after the wait ended turned graphics on")
		}
	})
}
