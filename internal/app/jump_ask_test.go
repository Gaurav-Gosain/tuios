package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func jumpAskTestOS(t *testing.T) (*OS, func(time.Duration)) {
	t.Helper()
	now := time.Unix(1000, 0)
	dialogClock = func() time.Time { return now }
	t.Cleanup(func() { dialogClock = time.Now })
	m, _ := sectionsTestOS(t, 120, 30)
	m.AttachedHost = "alpha"
	m.FederationHosts = []FederationHost{{Name: "alpha", Status: "up"}, {Name: "beta", Status: "up"}}
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage(`{"windows":[{"window_id":"w1","display_name":"logs"}]}`), nil
	}
	return m, func(d time.Duration) { now = now.Add(d) }
}

func openJump(t *testing.T, m *OS, args ...string) {
	t.Helper()
	cmd, refusal := m.askJump(args)
	if refusal != "" {
		t.Fatalf("refused: %s", refusal)
	}
	m.applyJumpChecked(cmd().(jumpCheckedMsg))
	if !m.JumpAskOpen() {
		t.Fatal("the question did not open")
	}
}

// TestJumpAskGoesBackToThisMachine: local names the machine the client runs
// on, not the host whose session it shows.
func TestJumpAskGoesBackToThisMachine(t *testing.T) {
	m, wait := jumpAskTestOS(t)
	openJump(t, m, "work", "local", "", "", "")
	if m.jumpAsk.host != "local" {
		t.Fatalf("the question is about %q, want local", m.jumpAsk.host)
	}
	went := ""
	m.SetSessionSwitchHookForTest(func(host, name string) error { went = host + ":" + name; return nil })
	wait(time.Second)
	m.JumpAskKey("down")
	cmd := m.JumpAskKey("enter")
	if cmd == nil {
		t.Fatal("enter on the second row did nothing")
	}
	m.applyJumpChecked(cmd().(jumpCheckedMsg))
	if went != "local:work" {
		t.Errorf("a yes went to %q, want local:work", went)
	}
}

// TestJumpAskIsNotAnsweredByTyping: the question opens while the person types
// in a pane. No text that ends with Enter may answer it, however slow. Down
// and Enter answer it only after a pause.
func TestJumpAskIsNotAnsweredByTyping(t *testing.T) {
	for _, gap := range []time.Duration{0, 200 * time.Millisecond, 700 * time.Millisecond} {
		for _, keys := range [][]string{
			{"j", "u", "s", "t", "space", "t", "enter"},
			{"g", "o", "down", "enter"},
			{"down", "down", "x", "enter"},
		} {
			if gap > 500*time.Millisecond && keys[1] == "o" {
				continue
			}
			m, wait := jumpAskTestOS(t)
			openJump(t, m, "main", "beta", "", "", "")
			for _, k := range keys {
				wait(gap)
				gatedKey(m, k, m.JumpAskKey)
			}
			if m.jumpAsk.busy {
				t.Errorf("%v with %s between the keys answered Go to", keys, gap)
			}
		}
	}
	m, wait := jumpAskTestOS(t)
	openJump(t, m, "main", "beta", "", "", "")
	gatedKey(m, "down", m.JumpAskKey)
	gatedKey(m, "enter", m.JumpAskKey)
	if m.jumpAsk.busy {
		t.Error("Down and Enter answered the question at the moment it opened")
	}
	if m.DialogTakesClick(0, 0) {
		t.Error("a click answered the question at the moment it opened")
	}
	wait(time.Second)
	gatedKey(m, "down", m.JumpAskKey)
	if gatedKey(m, "enter", m.JumpAskKey); !m.jumpAsk.busy {
		t.Error("Down and Enter did not answer a question that was open for a second")
	}
}

// TestJumpAskCloses: a question that nobody answers goes away, so it does not
// cover the screen and block the next one for ever.
func TestJumpAskCloses(t *testing.T) {
	m, _ := jumpAskTestOS(t)
	cmd, _ := m.askJump([]string{"main", "beta", "", "", ""})
	if m.applyJumpChecked(cmd().(jumpCheckedMsg)) == nil {
		t.Fatal("an open question has no end")
	}
}

// TestJumpAskNeedsAPerson: a client that only watches takes no input, so it
// must refuse the question.
func TestJumpAskNeedsAPerson(t *testing.T) {
	m, _ := jumpAskTestOS(t)
	m.DaemonClient = &session.TUIClient{ViewOnly: true}
	if _, refusal := m.askJump([]string{"main", "beta", "", "", ""}); refusal == "" {
		t.Error("a client that only watches took the question")
	}
}

// TestJumpAskOpensBeforeTheHostListArrives: a client that has just attached
// has no list of hosts yet. It asks its daemon about the host, so the question
// opens. A host that the daemon does not know gets a notice.
func TestJumpAskOpensBeforeTheHostListArrives(t *testing.T) {
	m, _ := jumpAskTestOS(t)
	m.FederationHosts = nil
	openJump(t, m, "main", "beta", "", "", "")

	m, _ = jumpAskTestOS(t)
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return nil, &session.HostConnectError{Host: "gamma", Code: session.ErrVerbUnknownHost, Message: "unknown host"}
	}
	cmd, _ := m.askJump([]string{"main", "gamma", "", "", ""})
	if msg := cmd().(jumpCheckedMsg); !strings.Contains(msg.stale, "no host named gamma") {
		t.Errorf("an unknown host gave %q", msg.stale)
	}
}
