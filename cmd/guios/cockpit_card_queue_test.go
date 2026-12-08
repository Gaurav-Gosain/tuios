package main

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

// TestQueuedReplyLeavesTheCardWhole is a regression test. At 800x560,
// with a question of two lines and a reply in the queue, the queued row
// sat on the bottom edge of the question card: the card's scroll area was
// cut with the card's own bottom gap, so the row touched the cut. The card
// must show whole when the pane has room for it, and when it does not, it
// must scroll with a gap above the queued row.
//
// How this could pass wrongly: the card could keep its height by pushing
// the reply box out of the pane, or the queued row could drop out of the
// layout. At every height the Send button must stay in the pane and the
// queued row must show below the card.
func TestQueuedReplyLeavesTheCardWhole(t *testing.T) {
	for _, h := range []int{330, 400, 430, 700} {
		t.Run(fmt.Sprint(h), func(t *testing.T) {
			ag := client.Agent{Session: "agents", Window: "w1", Name: "review", Harness: "claude-code"}
			a := &App{hosts: []*host{{conn: connConnecting}}}
			a.ck.agents = []client.Agent{ag}
			a.ck.items = []daemonclient.AttentionItem{{ID: "i1", Kind: daemonclient.AttentionQuestion, Session: "agents", Window: "w1", Name: "review",
				Summary: "Which branch should I rebase on: main, or the release branch the team cut on Friday for the next build?"}}
			a.ck.rows = []ckRow{{kind: ckRowAgent, group: ckNeeds, agent: 0, item: &a.ck.items[0], key: "a:" + ag.Key()}}
			a.ck.sel = a.ck.rows[0].key
			a.ck.reply.queued = map[string][]ckQueued{ag.Key(): {{ID: "q1", Window: "w1", Text: "main please"}}}
			tester := ui.NewTester(func(c *ui.Context) {
				fc := ui.Column(c.Key("focus")).Grow(1).AlignItems(ui.Stretch)
				a.ck.focusRect = fc.Bounds()
				fc.Children(func() {
					a.cockpitFocus(c, paletteFor(c))
				})
			}, 520, h)
			for range 8 {
				tester.Frame()
			}
			ck := &a.ck
			if ck.cardH <= 0 {
				t.Fatalf("no question card was drawn: %q", tester.Texts())
			}
			if send, ok := tester.Find("Send"); !ok || send.Y+send.H > float32(h)+0.5 {
				t.Errorf("ASSERTION: at 520x%d the Send button is not inside the pane (%v, found %v)", h, send, ok)
			}
			if h >= 700 && ck.cardView.H+0.5 < ck.cardH {
				t.Errorf("ASSERTION: at 520x%d the card shows %.0f of its %.0f pt; its bottom is cut", h, ck.cardView.H, ck.cardH)
			}
			row, ok := tester.Find("main please")
			if !ok {
				t.Fatalf("the queued reply is not shown: %q", tester.Texts())
			}
			if bottom := ck.cardView.Y + ck.cardView.H; h >= 400 && ck.cardView.H+0.5 < ck.cardH && row.Y < bottom+8 {
				t.Errorf("ASSERTION: at 520x%d the card is cut at %.0f and the queued row starts at %.0f, with no gap", h, bottom, row.Y)
			} else if row.Y < bottom {
				t.Errorf("ASSERTION: the queued row starts at %.0f, inside the card, which ends at %.0f", row.Y, bottom)
			}
		})
	}
}
