package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestBarStatusCountsMessagesAndTurns(t *testing.T) {
	items := []attentionRow{
		{Kind: session.AttentionMail, Count: 2, Seen: 1},
		{Kind: session.AttentionHeldMail, Count: 3},
		{Kind: session.AttentionMail, Count: 4, SnoozedUntil: 1},
		{Kind: session.AttentionFinished, Count: 3},
		{Kind: session.AttentionFinished},
	}
	st := foldBarStatus(items, nil)
	if st.Mail != 5 || st.Review != 4 || st.Class != "mail" || st.Text != "5" {
		t.Fatalf("Unexpected counts for mail and finished turns. Got %+v.", st)
	}
	if !strings.Contains(st.Tooltip, "5 messages for you.") || !strings.Contains(st.Tooltip, "4 turns to review.") {
		t.Errorf("The tooltip has incorrect counts. Got %q.", st.Tooltip)
	}
	st = foldBarStatus(items[3:], nil)
	if st.Class != "review" || st.Text != "4" {
		t.Errorf("Expected four turns to review. Got %+v.", st)
	}
}
