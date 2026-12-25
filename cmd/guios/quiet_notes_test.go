package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// TestOnlyWhatNeedsThePersonNotifies: a notice, a question that its lead holds
// and a finish that the person did not ask for raise no desktop notification.
//
// Negative control: with the first check cut to p.on, the held question and
// the finish of another agent notify.
func TestOnlyWhatNeedsThePersonNotifies(t *testing.T) {
	on, off := true, false
	policy := notePolicy{waiting: true, done: true, failed: true}
	every := policy
	every.cfg = config.NotifyConfig{Triggers: config.NotifyTriggers{Finished: &on, Mail: &off}}
	for _, tc := range []struct {
		name        string
		it          daemonclient.AttentionItem
		want, every bool
	}{
		{"approval", daemonclient.AttentionItem{Kind: daemonclient.AttentionApproval}, true, true},
		{"question", daemonclient.AttentionItem{Kind: daemonclient.AttentionQuestion}, true, true},
		{"question that the lead holds", daemonclient.AttentionItem{Kind: daemonclient.AttentionQuestion, WithParentUntil: 1}, false, false},
		{"notice", daemonclient.AttentionItem{Kind: daemonclient.AttentionNotice}, false, false},
		{"finish of an agent the person talks to", daemonclient.AttentionItem{Kind: daemonclient.AttentionFinished, Talked: true}, true, true},
		{"finish of another agent", daemonclient.AttentionItem{Kind: daemonclient.AttentionFinished}, false, true},
		{"error of another agent", daemonclient.AttentionItem{Kind: daemonclient.AttentionErrored}, false, false},
		{"mail to the person", daemonclient.AttentionItem{Kind: daemonclient.AttentionMail}, true, false},
	} {
		if _, got := noteFor(tc.it, policy); got != tc.want {
			t.Errorf("%s: notifies %v, want %v", tc.name, got, tc.want)
		}
		if _, got := noteFor(tc.it, every); got != tc.every {
			t.Errorf("%s with finished on and mail off in the config: notifies %v, want %v", tc.name, got, tc.every)
		}
	}
}

// TestAQuietItemMarksNoAgentAsWaiting: a notice leaves an agent as it is, and a
// child that asks its lead is at work. The count of the agents that need the
// person has neither.
//
// Negative control: without the first switch of ckStatus, both wait.
func TestAQuietItemMarksNoAgentAsWaiting(t *testing.T) {
	idle := client.Agent{Session: "web", Window: "w1", State: "idle"}
	child := client.Agent{Session: "web", Window: "w2", State: "needs_input"}
	notice := daemonclient.AttentionItem{ID: "1", Kind: daemonclient.AttentionNotice, Session: "web", Window: "w1"}
	held := daemonclient.AttentionItem{ID: "2", Kind: daemonclient.AttentionQuestion, Session: "web", Window: "w2", WithParentUntil: 1}
	if st, unread := ckStatus(idle, &notice); st != proto.Idle || unread {
		t.Errorf("a notice makes the agent %v", st)
	}
	if st, _ := ckStatus(child, &held); st != proto.Working {
		t.Errorf("a child that asks its lead is %v", st)
	}
	ck := cockpit{agents: []client.Agent{idle, child}, items: []daemonclient.AttentionItem{notice, held}}
	if n := len(ck.needs()); n != 0 {
		t.Errorf("%d agents need the person", n)
	}
	ck.items[1].WithParentUntil = 0
	if n := len(ck.needs()); n != 1 {
		t.Errorf("%d agents need the person after the lead gave no answer", n)
	}
}
