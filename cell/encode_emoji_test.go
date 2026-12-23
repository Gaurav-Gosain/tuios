package cell

import (
	"strings"
	"testing"
)

func TestTextAfterAJoinedEmojiHasAnAbsolutePlace(t *testing.T) {
	b := NewBuffer(40, 2, nil)
	b.SetString(0, 0, "Hi "+string([]rune{0x1F468, 0x200D, 0x1F469, 0x200D, 0x1F467}), 0)
	b.SetString(30, 0, "Make", 0)
	out := string(NewEncoder(DefaultCaps).Encode(nil, b, Cursor{}))
	if !strings.Contains(out, "\x1b[1;31HMake") && !strings.Contains(out, "\r\x1b[30CMake") {
		t.Fatalf("the place of the text depends on the width of the emoji: %q", out)
	}
}
