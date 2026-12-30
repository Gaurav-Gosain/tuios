package main

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
	"github.com/Gaurav-Gosain/tuios/internal/pairclient"
)

// TestPairRecovery distinguishes an unreachable machine from a code the server rejected.
func TestPairRecovery(t *testing.T) {
	link := pairclient.Link{Machine: "studio", PairAddrs: []string{"192.0.2.1:3210"}}
	for _, c := range []struct {
		err  error
		want phone.PairFault
		step string
	}{
		{context.DeadlineExceeded, phone.PairUnreachable, "Wi-Fi"},
		{syscall.ECONNREFUSED, phone.PairUnreachable, "tuios pair"},
		{&dc.ProtocolMismatchError{}, phone.PairFailed, "Update tuios"},
		{&pairclient.Error{Status: 503, Text: "Busy."}, phone.PairFailed, "tuios pair"},
		{&pairclient.Error{Status: 410}, phone.PairUsed, "tuios pair"},
	} {
		f, ok := errors.AsType[*phone.PairError](pairError(link, c.err))
		if !ok || f.Fault != c.want || !strings.Contains(f.Next, c.step) {
			t.Errorf("%T: got %+v, want %v and %q", c.err, f, c.want, c.step)
		}
	}
	if v := (saved{Name: "studio"}).advice(dial.FaultNoDaemon); !strings.Contains(v, "Start tuios") {
		t.Errorf("missing next step: %s", v)
	}
}
