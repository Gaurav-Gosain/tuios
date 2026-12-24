package session

import "testing"

// TestAnErrorPayloadHasCleanText: the message of a daemon error comes from
// another machine over a link, so it has no control characters once parsed.
func TestAnErrorPayloadHasCleanText(t *testing.T) {
	m, err := NewMessage(MsgError, &ErrorPayload{Message: "no\x1b[2J", Session: "a\x07"})
	if err != nil {
		t.Fatal(err)
	}
	var e ErrorPayload
	if err := m.ParsePayload(&e); err != nil {
		t.Fatal(err)
	}
	if e.Message != "no [2J" || e.Session != "a " {
		t.Fatalf("the payload keeps raw text: %q %q", e.Message, e.Session)
	}
}
