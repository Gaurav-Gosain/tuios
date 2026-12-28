package phone

import "testing"

// TestCommentMessage: a message has each quote with its comment below it.
func TestCommentMessage(t *testing.T) {
	notes := []replyComment{{"The **map**\r\n\r\nis ready.", "Wait."}, {"At noon.", "Use local time."}}
	const want = "> The **map**\n> \n> is ready.\n\nWait.\n\n> At noon.\n\nUse local time."
	if got := commentMessage(notes, ""); got != want {
		t.Fatalf("comments alone: %q", got)
	}
	if got := commentMessage(notes, "Thanks."); got != want+"\n\nThanks." {
		t.Fatalf("with text: %q", got)
	}
}
