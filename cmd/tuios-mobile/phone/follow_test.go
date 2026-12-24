package phone

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestWordsFollowAProjectThatGetsANewName: what the person typed for an agent,
// and the messages that wait for it, go where the agent is now, also when the
// name changed on the machine itself.
func TestWordsFollowAProjectThatGetsANewName(t *testing.T) {
	for name, rename := range map[string]func(*sendRig){
		"in the app": func(r *sendRig) { r.a.sessionRenamed("devbox", "web", "renamed") },
		"on the machine": func(r *sendRig) {
			m := &r.a.snap.Machines[0]
			m.State.Up = true
			m.State.Sessions = []dc.SessionRow{{Name: "renamed", ID: "s1"}}
			m.State.Agents = []dc.Agent{{Session: "renamed", Window: sendTo.Window, Harness: "codex"}}
			r.a.followNames()
		},
		"with another project of the old name": func(r *sendRig) {
			m := &r.a.snap.Machines[0]
			m.State = appui.State{Up: true, Sessions: []dc.SessionRow{{Name: "web", ID: "s2"}, {Name: "renamed", ID: "s1"}},
				Agents: []dc.Agent{{Session: "web", Window: "other", Harness: "codex"}, {Session: "renamed", Window: sendTo.Window, Harness: "codex"}}}
			r.a.followNames()
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSendRig(t, nil)
			r.a.stageOf(sendTo).id = "s1"
			r.add("queued")
			r.a.draft(talkDraft + sendTo.key()).Set("draft")
			talk := r.a.talkOf(sendTo)
			r.a.attachedAt(sendTo).note = "picture"
			r.a.path(sendTo)
			rename(r)
			next := r.a.places[0]
			if next.Session != "renamed" {
				t.Fatalf("the page is at %s", next.Session)
			}
			if len(r.a.unsentFor(next)) != 1 || r.a.draft(talkDraft+next.key()).Peek() != "draft" {
				t.Errorf("the message waits at %s, and the draft is %q", r.a.out.all()[0].Session, r.a.draft(talkDraft+next.key()).Peek())
			}
			if r.a.talkOf(next) != talk || talk.r.Session != "renamed" || r.a.attachedAt(next).note != "picture" {
				t.Error("the conversation or its pictures stay behind")
			}
			if st := r.a.stageOf(next); st.id != "s1" || st.at.Session != "renamed" {
				t.Errorf("the terminals are at %s with %s", st.at.Session, st.id)
			}
		})
	}
}

// TestAnIDDecidesBeforeAName: a project keeps to its own session when another
// one took its name.
func TestAnIDDecidesBeforeAName(t *testing.T) {
	r := newSendRig(t, nil)
	st := r.a.stageOf(sendTo)
	m := &r.a.snap.Machines[0]
	m.State.Up = true
	for _, c := range []struct {
		id   string
		rows []dc.SessionRow
		want string
	}{
		{"old", []dc.SessionRow{{Name: "web", ID: "other"}, {Name: "renamed", ID: "old"}}, "renamed"},
		{"old", []dc.SessionRow{{Name: "renamed", ID: "old"}, {Name: "web", ID: "other"}}, "renamed"},
		{"old", []dc.SessionRow{{Name: "web", ID: "other"}}, ""},
		{"", []dc.SessionRow{{Name: "web", ID: "other"}}, "web"},
		{"old", []dc.SessionRow{{Name: "web"}}, "web"},
	} {
		st.id = c.id
		m.State.Sessions = c.rows
		if got := r.a.whereIs(st); got != c.want {
			t.Errorf("%q in %v is at %q, not at %q", c.id, c.rows, got, c.want)
		}
	}
}
