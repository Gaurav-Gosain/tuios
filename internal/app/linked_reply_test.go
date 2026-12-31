package app

import (
	"io"
	"testing"
)

func TestLinkedDraftRetry(t *testing.T) {
	m, q := replyOS(t)
	send := func(edit string, fail bool) string {
		t.Helper()
		if !m.openHostReply("build", "work", "worker", "agent", "") {
			t.Fatal("Cannot open the linked reply")
		}
		if edit != "" {
			m.InboxReplyType(edit)
		}
		q.err = nil
		if fail {
			q.err = io.EOF
		}
		runMsg(t, m, m.InboxReplySend())
		p, ok := q.last("queue-prompt")
		id, _ := p["client_id"].(string)
		if !ok || id == "" {
			t.Fatal("The linked reply has no request ID")
		}
		return id
	}
	first := send("do this", true)
	if send("", true) != first {
		t.Fatal("Retry changed the request ID")
	}
	edited := send(" too", false)
	if edited == first {
		t.Fatal("The edited reply reused the request ID")
	}
	if send("do this too", false) == edited {
		t.Fatal("A new reply reused the request ID")
	}
}
