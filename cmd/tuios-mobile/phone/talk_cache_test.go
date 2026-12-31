package phone

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type keptFiles struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (k *keptFiles) hooks() Hooks {
	k.files = map[string][]byte{}
	return Hooks{Keep: func(name string, data []byte) error {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.files[name] = data
		return nil
	}, Kept: k.get}
}

func (k *keptFiles) get(name string) []byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.files[name]
}

// TestSavedTalkShowsAtOnce: a conversation that the device kept shows before
// its machine answers, and the answer takes its place without a gap.
func TestSavedTalkShowsAtOnce(t *testing.T) {
	disk := &keptFiles{}
	h := disk.hooks()
	first := newTalk(t, 3, 393, 852, h)
	first.a.start(TabHome, readerAt)
	first.until("the conversation", func() bool { return first.HasText(lineOf(3)) })
	first.until("the file", func() bool { return strings.Contains(string(disk.get(keptTalks)), lineOf(3)) })

	gate := make(chan struct{})
	r := newTalk(t, 5, 393, 852, h)
	r.a.B = &slowTalks{r.b, gate}
	r.a.start(TabHome, readerAt)
	r.settle()
	_, waits := r.AccessNamed("Loading the conversation")
	if !r.HasText(lineOf(3)) || r.HasText(lineOf(5)) || waits {
		t.Fatalf("the kept conversation does not show: %q", r.Texts())
	}
	close(gate)
	r.until("the new lines", func() bool { return r.HasText(lineOf(5)) })
	r.wantAll(5)
}

type slowTalks struct {
	*talkBack
	gate chan struct{}
}

func (b *slowTalks) Transcript(m, s, w, after, before string) (appui.Page, error) {
	<-b.gate
	return b.talkBack.Transcript(m, s, w, after, before)
}

// TestDraftsStayAfterARestart: a text that the person did not send is in the box
// again after the app starts again.
func TestDraftsStayAfterARestart(t *testing.T) {
	disk := &keptFiles{}
	h := disk.hooks()
	r := newTalk(t, 3, 393, 852, h)
	r.a.start(TabHome, readerAt)
	r.until("the conversation", func() bool { return r.HasText(lineOf(3)) })
	if err := r.Focus("Message reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("not yet")
	r.Advance(draftSettle)
	r.settle()
	again := newTalk(t, 3, 393, 852, h)
	again.a.start(TabHome, readerAt)
	again.until("the draft", func() bool { return again.a.draft(talkDraft+readerAt.key()).Peek() == "not yet" })
}

// TestARenameKeepsTheTalks: the new name is in the list of machines before the app
// hears of the rename. The conversation and the mute go to the new name.
func TestARenameKeepsTheTalks(t *testing.T) {
	r := newSendRig(t, nil)
	a := r.a
	a.savedTalks = []savedTalk{{Machine: "devbox", Session: "web", Window: "w1", Lines: []savedLine{{Text: "unique"}}}}
	a.Set(func(x *Settings) { x.mute("devbox", "w1", "reader") })
	r.b.set(func(m *Machine) { m.Name, m.Status.State = "studio", dc.TransportDown })
	a.step()
	a.later(func() { a.machineRenamed("devbox", "studio") })
	a.step()
	if len(a.savedTalks) != 1 || a.savedTalks[0].Machine != "studio" {
		t.Errorf("the conversations are %+v", a.savedTalks)
	}
	if x := a.Settings(); !x.Mutes("studio", "w1") || x.Mutes("devbox", "w1") {
		t.Errorf("the mutes are %q", x.Muted)
	}
}

// TestMessagesShowsWhatWaits: a message that waits on the page Messages opens its
// list there, also when the conversation was never open.
func TestMessagesShowsWhatWaits(t *testing.T) {
	r := newTalk(t, 0, 393, 852, Hooks{}, func(b *talkBack) {
		b.m.Status.State, b.m.State.Up, b.m.State.Agents = dc.TransportDown, false, nil
	})
	to := readerAt
	to.Kind, to.Harness = routeThread, ""
	r.a.start(TabHome, to)
	if _, err := r.a.send(to, message{Text: "unique"}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	r.openQueue()
	if _, ok := r.AccessNamed("Edit: unique"); !ok {
		t.Fatalf("the list does not show: %q", r.Texts())
	}
}

// TestSavedTalkLimitsAndRemoval: the device keeps the last 20 conversations in
// at most 2 MB, with nothing but the words of the person and the agent, and
// none of a machine that the person forgot.
func TestSavedTalkLimitsAndRemoval(t *testing.T) {
	disk := &keptFiles{}
	a := New(&talkBack{}, disk.hooks(), Settings{})
	store := func(machine, win, text string) {
		a.talkUses++
		tr := &talk{r: Route{Machine: machine, Session: "web", Window: win}, used: a.talkUses}
		tr.conv.Take(appui.Page{Entries: []appui.Entry{
			{ID: "1", Role: "assistant", Kind: "text", Text: text, Target: "private"},
			{ID: "2", Role: "tool", Kind: "tool_result", Text: "private"},
			{ID: "3", Role: "user", Kind: "text", Text: "private", Image: &transcriptview.Image{}},
		}})
		a.saveTalk(tr)
	}
	for i := range 22 {
		store("devbox", itoa(i), "small")
	}
	if len(a.savedTalks) != maxSavedTalks || a.savedTalks[maxSavedTalks-1].Window != "2" {
		t.Fatal("wrong eviction order")
	}
	for i := range 4 {
		store("devbox", itoa(i), strings.Repeat("<&>", 36000))
	}
	store("other", "3", "keep this")
	data := disk.get(keptTalks)
	var saved []savedTalk
	if len(data) > maxSavedBytes || json.Unmarshal(data, &saved) != nil || strings.Contains(string(data), "private") || len(saved) != maxSavedTalks {
		t.Fatalf("the file has %d bytes and %d conversations", len(data), len(saved))
	}
	a.snap = Snapshot{Machines: []Machine{{Name: "other"}}}
	a.syncTalks()
	if len(a.savedTalks) != maxSavedTalks {
		t.Fatal("a machine that is only absent lost its conversations")
	}
	a.forgetTalks("devbox")
	if strings.Contains(string(disk.get(keptTalks)), "devbox") || len(a.savedTalks) != 1 || a.savedTalks[0].Machine != "other" {
		t.Fatal("the app keeps the words of a machine that the person forgot, or it deleted the wrong ones")
	}
}

func TestOfflineReplyAfterRestartStaysWithTheConversation(t *testing.T) {
	for _, tc := range []struct {
		name, current string
		online        bool
	}{
		{"same conversation", "original", false},
		{"replacement", "replacement", false},
		{"waiting for messages", "replacement", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := (&keptFiles{}).hooks()
			first := newTalk(t, 3, 393, 852, h, func(b *talkBack) {
				b.m.State.Agents[0].AgentSessionID = "original"
			})
			first.a.start(TabHome, readerAt)
			first.until("the conversation", func() bool { return first.HasText(lineOf(3)) })

			r := newTalk(t, 4, 393, 852, h, func(b *talkBack) {
				b.m.Status.State, b.m.State.Up, b.m.State.Agents = dc.TransportDown, false, nil
			})
			gate := make(chan struct{})
			defer close(gate)
			r.a.B = &slowTalks{r.b, gate}
			r.a.start(TabHome, readerAt)
			r.until("the saved conversation", func() bool { return r.HasText(lineOf(3)) })
			reconnect := func() {
				r.b.set(func(m *Machine) {
					m.Status.State, m.State.Up = dc.TransportUp, true
					m.State.Agents = []dc.Agent{{Session: "web", Window: "w1", Name: "reader", Harness: "claude-code", AgentSessionID: tc.current}}
				})
				r.a.Redraw()
				r.settle()
			}
			if tc.online {
				reconnect()
			}
			if err := r.Focus("Message reader"); err != nil {
				t.Fatal(err)
			}
			r.Type("Please finish the review")
			r.settle()
			r.tap("Send")
			if !tc.online {
				reconnect()
			}
			r.until("a decision on the message", func() bool {
				list := r.a.out.all()
				return r.b.called("queue Please finish the review") || len(list) == 1 && list[0].State == sendOther
			})
			if sent := r.b.called("queue Please finish the review"); sent != (tc.current == "original") {
				t.Fatalf("The conversation is %q. The app queued the reply = %v.", tc.current, sent)
			}
		})
	}
}

// TestOnlyTerminalsDraft checks that a switch and a restart keep a conversation draft.
func TestOnlyTerminalsDraft(t *testing.T) {
	disk := &keptFiles{}
	h := disk.hooks()
	r := newTalk(t, 3, 393, 852, h)
	r.a.start(TabHome, readerAt)
	r.until("conversation", func() bool { return r.HasText(lineOf(3)) })
	if err := r.Focus("Message reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("keep this")
	r.settle()
	r.a.Set(func(s *Settings) { s.OnlyTerminals = true })
	r.settle()
	r.settle()
	if r.HasText("keep this") || r.HasText(lineOf(3)) {
		t.Fatal("a conversation remained visible")
	}
	r.a.Set(func(s *Settings) { s.OnlyTerminals = false })
	r.settle()
	again := newTalk(t, 3, 393, 852, h)
	again.a.start(TabHome, readerAt)
	again.until("draft", func() bool { return again.a.draft(talkDraft+readerAt.key()).Peek() == "keep this" })
}

// TestSavedTalkAfterTerminalRename checks a rename before the first conversation opens.
func TestSavedTalkAfterTerminalRename(t *testing.T) {
	disk := &keptFiles{}
	h := disk.hooks()
	if err := h.Keep(keptTalks, []byte(`[{"Machine":"devbox","Session":"web","Window":"w1","Lines":[{"Text":"saved"}]}]`)); err != nil {
		t.Fatal(err)
	}
	a := New(&talkBack{}, h, Settings{OnlyTerminals: true})
	a.sessionRenamed("devbox", "web", "site")
	restarted := New(&talkBack{}, h, Settings{})
	i := restarted.savedIndex(Route{Machine: "devbox", Session: "site", Window: "w1"})
	if i < 0 || len(restarted.savedTalks[i].Lines) != 1 || restarted.savedTalks[i].Lines[0].Text != "saved" {
		t.Fatalf("after rename: %s", disk.get(keptTalks))
	}
}
