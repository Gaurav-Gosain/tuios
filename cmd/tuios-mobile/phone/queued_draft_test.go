package phone

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestQueuedMessageLeavesOnlyOneCopy(t *testing.T) {
	for _, where := range []string{"preview", "inbox"} {
		t.Run(where, func(t *testing.T) {
			r := newSendRig(t, nil)
			h := (&keptFiles{}).hooks()
			a := r.a
			a.Hooks = h
			row := rowNow{Row: Row{Machine: sendTo.Machine, Agent: &r.b.m.State.Agents[0], Item: &dc.AttentionItem{Kind: dc.AttentionFinished, ID: "1", Window: sendTo.Window, Session: sendTo.Session}}, ok: true}
			key := replyDraft(row.Row)
			if where == "preview" {
				key = pageDraft + sendTo.key()
			}
			d := a.draft(key)
			d.Set("Use the full name")
			if err := a.saveDrafts(); err != nil {
				t.Fatal(err)
			}
			if where == "preview" {
				p := &webView{servers: servers{r: sendTo}, el: &PageElement{Path: "/report"}, comments: ui.NewSignal(true)}
				a.sendComment(p, commentTo{window: sendTo.Window, session: sendTo.Session, harness: sendTo.Harness, name: "reader"}, d)
			} else {
				q := &asked{a: a, row: func() rowNow { return row }}
				q.send(q.replyTo(), d, func() {})
			}
			if len(a.out.all()) != 1 || d.Peek() != "" {
				t.Fatal("The message did not reach the outbox.")
			}
			boot := New(r.b, h, Settings{})
			if len(boot.out.all()) != 1 || boot.draft(key).Peek() != "" {
				t.Fatalf("After restart the phone has %d messages and draft %q.", len(boot.out.all()), boot.draft(key).Peek())
			}
		})
	}
}
