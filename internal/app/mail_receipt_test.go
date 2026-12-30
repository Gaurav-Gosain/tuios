package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestMailboxReceiptKeepsThread(t *testing.T) {
	for _, s := range []string{"message 7 delivered to Build (w)", "Message 7 queued for Build (w).", "Message 7 is in the mailbox for Build (w)."} {
		if id := ckSentID(transcriptview.AgentCall{}, s); id != 7 {
			t.Errorf("%q lost id", s)
		}
	}
}
