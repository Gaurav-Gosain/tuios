package invisible

import (
	"encoding/json"
	"testing"
)

func TestOneLineAndJSONLeaveNothingATerminalActsOn(t *testing.T) {
	evil := string([]rune{'a', 0x1b, 0x07, 0x9b, '\r', '\n', 0x2028, 0x202e, 0x200b, 0xe0041, 'b'})
	if got := OneLine(evil); got != "a      b" {
		t.Errorf("OneLine gives %q", got)
	}
	if got := OneLine("a  b"); got != "a  b" {
		t.Errorf("OneLine changed plain text to %q", got)
	}
	if got := OneLine("x" + string([]byte{0x9b}) + "y"); got != "x"+string(rune(0xfffd))+"y" {
		t.Errorf("OneLine kept a raw byte: %q", got)
	}
	in := "[1,\n\t\"" + string([]rune{0x9b, 0x7f, 0x202e, 0xe0041, 0xe9}) + "\"]"
	out := JSON([]byte(in))
	for _, r := range out {
		if r != '\n' && r != '\t' && (r < 0x20 || r == 0x7f || r == 0x9b || Rune(r)) {
			t.Errorf("JSON kept %x in %q", r, out)
		}
	}
	var a, b []any
	if err := json.Unmarshal([]byte(in), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(out), &b); err != nil || a[1] != b[1] {
		t.Errorf("JSON changed the value to %q: %v", b, err)
	}
	if got := JSON([]byte("{\x1b[2J}")); got == "{\x1b[2J}" {
		t.Error("JSON kept an escape code outside a string")
	}
}
