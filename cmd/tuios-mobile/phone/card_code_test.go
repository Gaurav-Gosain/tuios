package phone

import "testing"

func TestLiveCardShowsProseOutsideCode(t *testing.T) {
	const words = "I updated the report."
	for _, md := range []string{
		"~~~go\ncode\n~~~\n" + words,
		"~~~~\n~~~\ncode\n~~~~\n" + words,
		"~~~text\rdata\r~~~\r" + words,
		"\x60\x60\x60\x60md\n\x60\x60\x60\ncode\n\x60\x60\x60\x60\n" + words,
		words + "\n~~~\ncode\n~~~",
	} {
		if got := spoken(md); got != words {
			t.Errorf("The live card shows %q for %q.", got, md)
		}
	}
	if got := spoken("~~~text\ncode"); got != "" {
		t.Errorf("The live card shows unfinished code %q.", got)
	}
}
