package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

// TestQuestionCardSaysWhenTheReplyGoes is a regression test. The
// question card said "Write the answer in the reply box. Enter sends it."
// The reply did not go: it was queued, and the queue types it only when
// the agent is idle or done. The queued row said "Waits until the call is
// answered.", where no call was open. The card and the row must say what
// happens.
//
// How this could pass wrongly: an approval could get the question's words
// too. It must keep "Waits until the call is answered.".
func TestQuestionCardSaysWhenTheReplyGoes(t *testing.T) {
	ag := client.Agent{Session: "s1", Window: "w1"}
	a := &App{}
	a.ck.items = []daemonclient.AttentionItem{{Session: "s1", Window: "w1", Kind: daemonclient.AttentionQuestion}}
	why := a.ckCardWaitWhy(ag)
	if strings.Contains(why, "call") || !strings.Contains(why, "idle or done") {
		t.Errorf("ASSERTION: a reply queued on a question reads %q", why)
	}
	hint := locales.CockpitAnswerByReply()
	if strings.Contains(hint, "Enter sends it") || !strings.Contains(hint, "idle or done") {
		t.Errorf("ASSERTION: the question card reads %q, which does not say when the answer goes", hint)
	}
	a.ck.items[0].Kind = daemonclient.AttentionApproval
	if got := a.ckCardWaitWhy(ag); got != locales.CockpitWaitsForAnswer() {
		t.Errorf("an approval card reads %q, want %q", got, locales.CockpitWaitsForAnswer())
	}
	a.ck.items = nil
	if a.ckCardWaits(ag) {
		t.Errorf("with no card open, the reply should not wait")
	}
}
