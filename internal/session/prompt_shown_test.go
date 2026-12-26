package session

import (
	"strings"
	"testing"
	"time"
)

// TestTheNextPromptMovesItsItem: two commands in a row ask the same question.
// A client that read the first one hears that the screen shows another, though
// the state and the summary stay. A running timer and a prompt that nobody read
// tell it nothing.
//
// Negative control: with notePromptScreen not called from the screen look, the
// item keeps its seq.
func TestTheNextPromptMovesItsItem(t *testing.T) {
	d, sp := startTestDaemon(t)
	ag := startBlockedAgent(t, d, sp, "next", "claude-code", "approve")
	c := dialVerb(t, sp)
	w, _ := findWindowState(ag.sess.GetState(), ag.window)
	pty := ag.sess.GetPTY(w.PTYID)
	seq := func() float64 {
		t.Helper()
		items := attentionItems(t, c)
		if len(items) != 1 {
			t.Fatalf("want one item: %v", items)
		}
		n, _ := items[0]["seq"].(float64)
		return n
	}
	show := func(command string) {
		t.Helper()
		paintPane(t, pty, strings.Repeat("─", 8)+"\r\n Bash command\r\n   "+command+"\r\n Do you want to proceed?\r\n ❯ 1. Yes\r\n   2. No\r\n")
		pty.runScreenLook()
	}
	eventually(t, "the item is there", 5*time.Second, func() bool { return len(attentionItems(t, c)) == 1 })
	show("go test ./...")
	before := seq()
	show("go vet ./...")
	if got := seq(); got != before {
		t.Fatalf("a prompt that nobody read moved the item from %v to %v", before, got)
	}
	peek(t, c, "next", ag.window)
	show("go vet ./...")
	if got := seq(); got != before {
		t.Fatalf("the same prompt moved the item from %v to %v", before, got)
	}
	show("rm -rf build")
	after := seq()
	if after <= before {
		t.Fatalf("the next prompt did not move the item: seq %v, was %v", after, before)
	}
	show("rm -rf build")
	if got := seq(); got != after {
		t.Fatalf("the item moves again for the same prompt: %v, was %v", got, after)
	}
}
