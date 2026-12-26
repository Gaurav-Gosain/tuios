package session

import (
	"strings"
	"testing"
)

func TestFinishNewsCountsUnreadMail(t *testing.T) {
	d, _, parent, worker, _ := mailFixture(t, "read")
	s := d.manager.GetSession("a")
	lead := newsLead{ref: PaneRef{Session: s.Name(), Window: parent}}
	if err := s.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, worker)
		if err != nil {
			return err
		}
		w := &st.Windows[i]
		w.StartedBy, w.AgentLink = &lead.ref, &AgentLink{}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		line, _, _, ok := d.newsLineOf(lead, childNews{window: worker, finished: true})
		if !ok || !line.finished || line.text != "finished its turn."+want {
			t.Errorf("finish news = %+v, want suffix %q", line, want)
		}
	}
	send := func(to string) {
		mustMail(t, d.agents, s.ID, AgentMessage{Kind: agentMsgDirect, To: to, Text: "private"})
	}
	send(parent)
	check("")
	send(worker)
	d.agents.takeNotice(s.ID, worker, false, false)
	check(" It has 1 unread message.")
	send(worker)
	check(" It has 2 unread messages.")
	if got := d.agents.unreadFor(s.ID, worker); len(got) != 2 || !strings.Contains(got[0].Text, "private") {
		t.Fatalf("news changed the inbox: %+v", got)
	}
	d.agents.read(s.ID, readQuery{inbox: worker})
	check("")
}
