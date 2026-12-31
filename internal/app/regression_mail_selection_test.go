package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestMailSelectionDoesNotMoveToAnotherMessage(t *testing.T) {
	m := mailOS(t)
	message := func(id uint64, body string) session.AgentMessage {
		mm := mail(id, "cccccccc3333", "build", "bbbbbbbb2222", "test", "", body)
		mm.ThreadID = 1
		return mm
	}
	st := &m.AgentMail
	st.Thread = 1
	m.ShowAgentMail = true
	st.Messages = []session.AgentMessage{message(2, "bravo")}
	m.renderAgentMailThread()
	for i, r := range st.view.rows {
		if r.line == 0 {
			st.sel = agentMailSel{on: true, anchor: agentMailPos{row: i}, head: agentMailPos{row: i, col: 4}}
			break
		}
	}
	st.Messages = append(st.Messages, message(3, "delta"))
	m.renderAgentMailThread()
	if got := st.view.selText(st.sel); got != "bravo" {
		t.Fatalf("The selection contains %q.", got)
	}
	st.Loading = true
	m.applyAgentMailLoaded(AgentMailLoadedMsg{Messages: []session.AgentMessage{message(1, "alpha")}})
	m.renderAgentMailThread()
	if st.sel.on || st.sel.down {
		t.Fatalf("The selection moved to %q.", st.view.selText(st.sel))
	}
}
