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

// TestQueuedTextsFollowTheProject: the machine has a message of two lines, and
// the project gets another name. The app still has the whole text, also when the
// machine says only then that it took the message.
func TestQueuedTextsFollowTheProject(t *testing.T) {
	const words = "first line\nsecond line"
	rename := func(r *sendRig) {
		r.a.stageOf(sendTo).id = "s1"
		r.b.m.State.Up = true
		r.b.m.State.Sessions = []dc.SessionRow{{Name: "web", ID: "s2"}, {Name: "renamed", ID: "s1"}}
		r.b.m.State.Agents = []dc.Agent{{Session: "renamed", Window: sendTo.Window, Harness: "codex"}}
		r.a.snap.Machines = []Machine{r.b.m}
		r.a.followNames()
	}
	to := sendTo
	to.Session = "renamed"
	queued := Queued{Daemon: "one", ID: "q1", Preview: "first line"}
	t.Run("in the queue", func(t *testing.T) {
		r := newSendRig(t, nil)
		r.a.keepText(sendTo, "one", "q1", words)
		rename(r)
		if got := r.a.textOf(to, queued); got != words {
			t.Errorf("the app has %q", got)
		}
	})
	t.Run("on its way", func(t *testing.T) {
		r := newSendRig(t, nil)
		r.add(words)
		u := r.a.out.all()[0]
		u.Daemon = "one"
		rename(r)
		r.a.sendDone(u, false, true, "q1", nil)
		if got := r.a.textOf(to, queued); got != words {
			t.Errorf("the app has %q", got)
		}
	})
}

func TestPreviewDraftFollowsProjectRename(t *testing.T) {
	h := (&keptFiles{}).hooks()
	r := newTalk(t, 0, 393, 852, h)
	page := readerAt
	page.Kind, page.N = routePreviewPage, 5173
	r.a.draft(pageDraft + page.key()).Set("Make the button taller")
	r.a.keepDrafts()
	r.a.sessionRenamed(page.Machine, page.Session, "shop")
	r.Advance(draftSettle)
	r.settle()
	page.Session = "shop"
	again := New(r.b, h, Settings{})
	if got := again.draft(pageDraft + page.key()).Peek(); got != "Make the button taller" {
		t.Fatalf("The preview restored %q after the rename.", got)
	}
}
