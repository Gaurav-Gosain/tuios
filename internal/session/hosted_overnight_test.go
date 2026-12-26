package session

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/x/xpty"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type overnightPTY struct{ xpty.Pty }

func (*overnightPTY) Close() error { return nil }

func TestHostedPaneSurvivesOvernight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := &captureConn{}
		hp := &hostedPane{id: "12345678", pty: &overnightPTY{}, conn: first, grace: config.LinkPolicyFor(nil, "laptop").HostedGrace}
		hp.startOnce.Do(func() {})
		hp.detach(first)
		time.Sleep(12 * time.Hour)
		if !hp.attach(&captureConn{}, 0) {
			t.Fatal("The pane closed during the night.")
		}
		hp.end()
		if !hp.ended() {
			t.Fatal("Closing the pane did not end it immediately.")
		}
	})
}
