//go:build sim

package simworld

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (c *Client) railRow(name string) (row, col int, current bool) {
	for i, line := range strings.Split(c.Screen(), "\n") {
		at := strings.LastIndex(line, "│")
		if at < 0 {
			continue
		}
		if rail := line[at:]; strings.Contains(rail, name) {
			before, _, _ := strings.Cut(rail, name)
			return i, ansi.StringWidth(line[:at] + before), strings.Contains(rail, "▎")
		}
	}
	return -1, 0, false
}

func (c *Client) clickRail(name string) {
	c.w.T.Helper()
	row, col, _ := c.railRow(name)
	if row < 0 {
		c.w.T.Fatalf("%s is not in the sidebar:\n%s", name, c.Screen())
	}
	c.Click(col+1, row)
}

func (c *Client) onRail(name string, limit time.Duration) time.Duration {
	c.w.T.Helper()
	return c.w.Until("the client is on "+name, limit, func() (bool, string) {
		_, _, current := c.railRow(name)
		return current, c.Screen()
	})
}

// TestASilentLinkIsFound is the world's version of the end to end tests
// TestASilentLinkIsFoundAndTheRailStillOpensItsSessions and
// TestAHostSessionStaysAttached.
func TestASilentLinkIsFound(t *testing.T) {
	Run(t, func(w *World) {
		w.Config("[startup]\nopen_default_window = true\ntiled = true\n")
		far := w.Machine()
		link := LinkTo(far)
		home := w.Machine(func(c *session.DaemonConfig) {
			c.Hosts, c.HostDial = []federation.Host{{Name: "build", Addr: "unused"}}, link.Dial
		})
		far.Call("", "new-session", params{"name": "far-quiet"})
		home.Call("", "new-session", params{"name": "elsewhere"})
		c := home.Attach("home", 120, 30)
		c.Shows("far-quiet", time.Minute)

		link.Freeze()
		c.clickRail("far-quiet")
		c.Shows("Connecting to build", 5*time.Second)
		c.clickRail("elsewhere")
		c.onRail("elsewhere", 5*time.Second)
		w.Sleep(10 * time.Minute)
		c.onRail("elsewhere", 0)

		link.Freeze()
		c.clickRail("far-quiet")
		t.Logf("a click on a frozen link opened the session after %s", c.onRail("far-quiet", 18*time.Second))
		w.Sleep(time.Second)
		c.Keys("echo AFTER-CL\"\"ICK\r")
		c.Shows("AFTER-CLICK", 5*time.Second)

		dials := link.Dials
		for range 60 {
			w.Sleep(time.Minute)
			if strings.Contains(c.Screen(), "Reconnecting to build") || link.Dials != dials {
				t.Fatalf("the link dropped on its own:\n%s", c.Screen())
			}
		}

		link.Freeze()
		t.Logf("an idle frozen link was found after %s", c.Shows("Reconnecting to build", 40*time.Second))
		w.Until("the link comes back", 30*time.Second, func() (bool, string) {
			s := c.Screen()
			return !strings.Contains(s, "Reconnecting to build"), s
		})
		c.Keys("echo AFTER-ID\"\"LE\r")
		c.Shows("AFTER-IDLE", 5*time.Second)
		if hosts := Text(home.Call("", "list-hosts", nil)); !strings.Contains(hosts, "stopped answering") {
			t.Errorf("the list of machines does not say that the host stopped answering:\n%s", hosts)
		}
	})
}
