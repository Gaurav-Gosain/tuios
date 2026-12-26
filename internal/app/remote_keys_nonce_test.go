package app

import (
	"encoding/json"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

type signedCalls struct{ verbs []string }

func (s *signedCalls) call(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
	if n, _ := params["human_nonce"].(string); n != "" {
		s.verbs = append(s.verbs, verb)
	}
	return json.RawMessage(`{}`), nil
}

func runSignedCmd(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if b, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range b {
			runSignedCmd(c)
		}
	}
}

type signedPath struct {
	name  string
	setup func(t *testing.T, m *OS)
	act   func(m *OS) tea.Cmd
}

func signedPaths() []signedPath {
	draft := func(text string) *composer.Model {
		c := composer.New(composer.Options{})
		c.SetText(text)
		return c
	}
	return []signedPath{
		{name: "tml input", act: func(m *OS) tea.Cmd {
			return m.tmlInput(&tmlView{id: "s1"}, tmlInputReq{closing: true})
		}},
		{name: "tml place", setup: func(t *testing.T, m *OS) {
			m.tml.views = map[string]*tmlView{"s1": {id: "s1"}}
		}, act: func(m *OS) tea.Cmd {
			return m.tmlTogglePlacement(&terminal.Window{ID: "w1", Kind: session.WindowKindTML, URI: session.TMLURIPrefix + "s1"})
		}},
		{name: "dismiss", act: func(m *OS) tea.Cmd { return m.inboxDismissCmd("i1", false) }},
		{name: "seen dismiss", act: func(m *OS) tea.Cmd { return m.inboxDismissCmd("i1", true) }},
		{name: "mark", act: func(m *OS) tea.Cmd {
			return m.inboxMarkCmd(map[string]any{"id": "i1", "action": "snooze"}, "agent", "Snoozed")
		}},
		{name: "kanban stage", act: func(m *OS) tea.Cmd {
			return m.kanbanSetStage(session.TaskRow{ID: "t1", Session: "s", Stage: "todo"}, "doing")
		}},
		{name: "kanban add", setup: func(t *testing.T, m *OS) {
			m.Inbox.ck.kb.add = &kbNewCard{session: "s", stage: "todo", ed: draft("a card")}
		}, act: func(m *OS) tea.Cmd { return m.kanbanAddSend() }},
		{name: "thread page", act: func(m *OS) tea.Cmd {
			return m.threadPageCmd(&agentThread{key: "k", session: "s", window: "w"}, "")
		}},
		{name: "reply history add", act: func(m *OS) tea.Cmd {
			return m.replyHistoryAdd("s", "w", []composer.Part{{Text: "hi"}})
		}},
		{name: "spawn", setup: func(t *testing.T, m *OS) {
			m.Inbox.ck.spawn = &spawnSheet{
				task: draft("fix the build"), model: draft(""), branch: draft(""), base: draft(""),
				agents: []spawnAgent{{id: "sh", cmd: "sh", installed: true}},
				read:   true,
				card:   &spawnCard{session: "s", id: "t1"},
			}
			m.SessionName = "s"
		}, act: func(m *OS) tea.Cmd { return m.spawnStart() }},
	}
}

func TestSignedCallsRefuseKeysThePersonDidNotPress(t *testing.T) {
	for _, p := range signedPaths() {
		t.Run(p.name, func(t *testing.T) {
			for _, origin := range []string{"person", "send-keys", "tape"} {
				m := inboxOS(t, zeroSettle())
				rec := &signedCalls{}
				m.SetInboxVerbCaller(rec.call, func() string { return "nonce-1" })
				if p.setup != nil {
					p.setup(t, m)
				}
				var made tea.Cmd
				prev := getInputHandler()
				SetInputHandler(func(_ tea.Msg, o *OS) (tea.Model, tea.Cmd) {
					made = p.act(o)
					return o, nil
				})
				key := tea.KeyPressMsg{Code: 'x', Text: "x"}
				switch origin {
				case "person":
					m.Update(key)
				case "send-keys":
					m.Update(RemoteKeyMsg{Key: key})
				case "tape":
					m.pressingTapeKeys = true
					m.Update(key)
					m.pressingTapeKeys = false
				}
				SetInputHandler(prev)
				runSignedCmd(made)
				switch {
				case origin == "person" && len(rec.verbs) == 0:
					t.Fatalf("ASSERTION: the person's key made no signed call; the case does not reach it")
				case origin != "person" && len(rec.verbs) != 0:
					t.Errorf("a key from %s made signed calls %v", origin, rec.verbs)
				}
			}
		})
	}
}

// TestAStartThatWaitsKeepsWhoPressed starts an agent for a card before the
// list of agents came. The start happens later, with no key, so the sheet must
// remember if the person pressed. A key from send-keys must not sign the card,
// also when the person moves the mouse before the start.
func TestAStartThatWaitsKeepsWhoPressed(t *testing.T) {
	spawn := signedPaths()[len(signedPaths())-1]
	for _, origin := range []string{"person", "send-keys"} {
		m := inboxOS(t, zeroSettle())
		rec := &signedCalls{}
		m.SetInboxVerbCaller(rec.call, func() string { return "nonce-1" })
		spawn.setup(t, m)
		s := m.Inbox.ck.spawn
		s.read = false
		prev := getInputHandler()
		SetInputHandler(func(_ tea.Msg, o *OS) (tea.Model, tea.Cmd) { return o, o.spawnStart() })
		key := tea.KeyPressMsg{Code: 'x', Text: "x"}
		if origin == "person" {
			m.Update(key)
		} else {
			m.Update(RemoteKeyMsg{Key: key})
		}
		SetInputHandler(func(_ tea.Msg, o *OS) (tea.Model, tea.Cmd) { return o, nil })
		m.Update(tea.MouseMotionMsg{X: 1, Y: 1})
		SetInputHandler(prev)
		if !s.startWhenRead {
			t.Fatalf("%s: the sheet does not wait, it says %q", origin, s.notice)
		}
		s.read = true
		runSignedCmd(m.spawnStartAfterWait(s))
		if signed := len(rec.verbs) != 0; signed != (origin == "person") {
			t.Errorf("a waiting start from %s: signed calls %v", origin, rec.verbs)
		}
	}
}
