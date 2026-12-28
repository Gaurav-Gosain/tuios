package transcriptview

import "testing"

func TestWithoutPictureNotes(t *testing.T) {
	for in, want := range map[string]string{
		"[Image #1] what do you see here?":                                    "what do you see here?",
		"Look at [Image #1] and [Image #2].":                                  "Look at and .",
		"[Image: source: /run/user/1000/paste/a b.png]":                       "",
		"[Image: original 390x3102, displayed at 324x2576. Multiply by 1.2.]": "",
		"Make it blue.\n[Image: source: /tmp/a.png]\nAnd round.":              "Make it blue.\nAnd round.",
		"The text [Image: source: x] in a line stays.":                        "The text [Image: source: x] in a line stays.",
		"No picture.": "No picture.",
	} {
		if got := WithoutPictureNotes(in); got != want {
			t.Errorf("%q gives %q, want %q", in, got, want)
		}
	}
}
