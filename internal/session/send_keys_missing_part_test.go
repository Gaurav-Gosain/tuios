package session

import "testing"

func TestSendKeysRejectsMissingChordPart(t *testing.T) {
	for _, s := range []string{"ctrl++c", "+Enter", "alt++a"} {
		if _, err := parseSendKeys(s, 1); err == nil {
			t.Errorf("%q silently became another key", s)
		}
	}
	for _, s := range []string{"+", "alt++", "ctrl+c"} {
		if _, err := parseSendKeys(s, 1); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
}
