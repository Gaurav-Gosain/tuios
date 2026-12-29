package session

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func openStream(t *testing.T, c *verbConn, params map[string]any) {
	t.Helper()
	if ack := result(t, callP(c, t, "subscribe", params)); ack["type"] != EventSubscribed {
		t.Fatalf("subscribe answered %v", ack)
	}
}

func wantStreamEnd(t *testing.T, c *verbConn) {
	t.Helper()
	ev := readEvent(t, c)
	if ev["type"] != EventSubscriptionEnded || ev["reason"] != EndedAccess || !strings.Contains(jsonParams(ev), "this event stream ended") {
		t.Errorf("the stream wrote %v, want its end with the reason", ev)
	}
	if line, err := c.r.ReadBytes('\n'); err == nil {
		t.Errorf("the stream goes on after its end: %s", line)
	}
}

// TestAStreamEndsWhenItsCallerMayNotReadAnyMore: the caller of an open stream
// loses its access. The stream says so and ends, with no event after the cut,
// also when no event comes.
func TestAStreamEndsWhenItsCallerMayNotReadAnyMore(t *testing.T) {
	message := func(d *Daemon, window string) {
		d.events.publish(streamEvent{Type: EventAgentMessage, Session: "a", Window: window, Title: afterCut})
	}
	for _, quiet := range []bool{false, true} {
		t.Run(map[bool]string{false: "with an event", true: "with no event"}[quiet], func(t *testing.T) {
			d, sp, a1, a2, _ := scopeFixture(t)
			d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
			d.manager.grants.set(a1, new(GrantRead))
			c := dialVerb(t, sp)
			openStream(t, c, map[string]any{"types": []string{EventAgentMessage}})
			d.manager.grants.set(a1, new(Grants))
			if !quiet {
				message(d, a2)
			}
			wantStreamEnd(t, c)
		})
	}
	t.Run("linked machine", func(t *testing.T) {
		d, sp, _, a2, _ := scopeFixture(t)
		policy := func(allow ...string) {
			d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: allow}})
		}
		policy(config.LinkAllowList)
		c := dialLink(t, sp)
		result(t, linkPeer(t, c, "laptop"))
		openStream(t, c, map[string]any{"types": []string{EventAgentMessage}})
		policy(config.LinkAllowOpen)
		message(d, a2)
		wantStreamEnd(t, c)
	})
	t.Run("pane moved out of reach", func(t *testing.T) {
		d, sp, a1, a2, _ := scopeFixture(t)
		d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
		c := dialVerb(t, sp)
		restrict(t, c, map[string]any{"scope": "own"})
		openStream(t, c, map[string]any{"session": "a", "window": a2, "types": []string{EventAgentMessage}})
		d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
		result(t, callP(dialVerb(t, sp), t, "move-window", map[string]any{"session": "a", "window": a2, "to_session": "b"}))
		wantStreamEnd(t, c)
	})
}

// TestAStreamLosesOnlyWhatItsCallerLost: a pane that held admin keeps read.
// Its stream goes on for its own session and stops for the others.
func TestAStreamLosesOnlyWhatItsCallerLost(t *testing.T) {
	d, sp, a1, a2, b1 := scopeFixture(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	d.manager.grants.set(a1, new(GrantAdmin))
	c := dialVerb(t, sp)
	openStream(t, c, map[string]any{"types": []string{EventAgentMessage}, "hosts": true})
	d.events.publish(streamEvent{Type: EventAgentMessage, Session: "b", Window: b1, Title: "before"})
	if ev := readEvent(t, c); ev["title"] != "before" {
		t.Fatalf("setup: the stream wrote %v", ev)
	}
	d.manager.grants.set(a1, new(GrantRead))
	d.events.publish(streamEvent{Type: EventAgentMessage, Session: "b", Window: b1, Title: afterCut})
	d.events.publish(streamEvent{Type: EventAgentMessage, Session: "a", Window: a2, Title: "own"})
	if ev := readEvent(t, c); ev["title"] != "own" {
		t.Errorf("the stream wrote %v, want only the message of its own session", ev)
	}
}

// TestAStreamOfThePersonGoesOn: a change of the rights of a pane takes nothing
// from the person at a terminal.
func TestAStreamOfThePersonGoesOn(t *testing.T) {
	d, sp, a1, _, b1 := scopeFixture(t)
	c := dialVerb(t, sp)
	openStream(t, c, map[string]any{"types": []string{EventAgentMessage}})
	d.manager.grants.set(a1, new(Grants))
	d.events.publish(streamEvent{Type: EventAgentMessage, Session: "b", Window: b1, Title: "still here"})
	if ev := readEvent(t, c); ev["title"] != "still here" {
		t.Errorf("the stream of the person wrote %v", ev)
	}
}

// TestAStreamChecksOnlyAfterAChange: an event alone does not check the access
// again, and a caller that is no person is checked again after a second.
func TestAStreamChecksOnlyAfterAChange(t *testing.T) {
	d, _, a1, _, _ := scopeFixture(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	setGrantsAsPerson(t, d, a1, "none")
	cs := &connState{}
	cs.paneView.Store(&paneAuth{window: a1})
	s := d.streamAccess(cs, d.admission("subscribe"))
	d.settle()
	if verr := s.lost(); verr != nil {
		t.Errorf("nothing changed, and the stream was checked again: %v", verr)
	}
	s.a.at = s.a.at.Add(-2 * accessRecheckAfter)
	if s.lost() == nil {
		t.Error("the stream was not checked again after two seconds")
	}
}

// TestAHerdrStreamEndsWhenItsCallerMayNotReadAnyMore is the same rule for
// events.subscribe on the herdr socket.
func TestAHerdrStreamEndsWhenItsCallerMayNotReadAnyMore(t *testing.T) {
	d, sp, a1, _, _ := scopeFixture(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	d.manager.grants.set(a1, new(GrantRead))
	conn, err := net.Dial("unix", HerdrSocketPath(sp))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	req, _ := json.Marshal(map[string]any{"id": "s", "method": "events.subscribe", "params": map[string]any{"subscriptions": []any{map[string]any{"type": "pane.created"}}}})
	_, _ = conn.Write(append(req, '\n'))
	r := bufio.NewReader(conn)
	if ack, _ := r.ReadString('\n'); !strings.Contains(ack, "subscription_started") {
		t.Fatalf("setup: events.subscribe answered %s", ack)
	}
	d.manager.grants.set(a1, new(Grants))
	line, _ := r.ReadString('\n')
	if !strings.Contains(line, "forbidden") || !strings.Contains(line, "this event stream ended") {
		t.Errorf("the stream wrote %q, want its end with the reason", line)
	}
	if more, err := r.ReadString('\n'); err == nil {
		t.Errorf("the stream goes on after its end: %s", more)
	}
}
