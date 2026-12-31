package editor

import (
	"strings"
	"testing"
)

func TestTablePasteKeepsIntegerDigits(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "quiz")}, 150, 44)
	click(t, h, "Teams")
	h.Paste("ID,Team\n9007199254740992,A\n9007199254740993,B\n")
	h.Press("enter")
	if !strings.Contains(string(e.Source()), `"ID":"9007199254740993"`) {
		t.Fatalf("The pasted ID changed. Got %s", e.Source())
	}
	if v := string(tableValue("9007199254740993")); v != `"9007199254740993"` {
		t.Fatalf("The linked ID changed to %s.", v)
	}
}
