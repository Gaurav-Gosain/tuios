package kit

import "testing"

func TestSingleLineInitialText(t *testing.T) {
	var in Input
	in.SetValue("one\r\ntwo\tthree")
	if got := in.Value(); got != "one two three" {
		t.Fatalf("input = %q", got)
	}
}
