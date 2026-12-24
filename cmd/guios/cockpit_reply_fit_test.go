package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

func TestHeldReplyFits(t *testing.T) {
	ag := client.Agent{Session: "agents", Window: "w1", Name: "review", Harness: "claude-code"}
	a := &App{hosts: []*host{{conn: connConnecting}}}
	a.usage = &usageView{panes: map[string]*paneUsage{usageKey(ag.Session, ag.Window): {}}}
	ck := &a.ck
	ck.agents = []client.Agent{ag}
	ck.items = []daemonclient.AttentionItem{{ID: "i1", Kind: daemonclient.AttentionApproval, Session: ag.Session, Window: ag.Window, Name: ag.Name, RequestID: "req", Options: []string{"once", "deny"}, DenyMessage: true, Summary: "Check the export"}}
	ck.rows = []ckRow{{kind: ckRowAgent, group: ckNeeds, agent: 0, item: &ck.items[0], key: "a:" + ag.Key()}}
	ck.sel, ck.tab = ck.rows[0].key, tabThread
	ck.threads = map[string]*ckThread{threadKey(ag): {failed: true}}
	ck.reasonFor = "i1"
	ck.peek = &ckPeek{window: ag.Window}
	tester := ui.NewTester(func(c *ui.Context) {
		fc := ui.Column(c.Key("focus")).Grow(1).AlignItems(ui.Stretch)
		ck.focusRect = fc.Bounds()
		fc.Children(func() { a.cockpitFocus(c, paletteFor(c)) })
	}, 480, 550)
	for range 8 {
		tester.Frame()
	}
	for _, label := range []string{ckDecisionWords("once"), ckDecisionWords("deny")} {
		if b, ok := tester.Find(label); !ok || b.H < 16 || b.Y+b.H > ck.cardView.Y+ck.cardView.H {
			t.Errorf("%s %v, card %v", label, b, ck.cardView)
		}
	}
	r, ok := tester.Find("Send")
	if !ok || r.H == 0 || r.Y+r.H > 550 {
		t.Errorf("send %v, reply %v, card %v", r, ck.replyBox, ck.cardView)
	}
}
