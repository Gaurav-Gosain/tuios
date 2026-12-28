package transcriptview

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

var (
	pictureNote = lazyre.New(`(?m)^\[Image: (?:source: |original \d+x\d+)[^\]\n]*\][ \t]*(?:\n|$)`)
	pictureMark = lazyre.New(`\[Image #\d+\][ \t]?`)
)

// WithoutPictureNotes is text without what a harness writes in the place of a
// picture: its number, and a line with its path or its size. It is for a message
// whose pictures show, and is empty when the text had nothing else.
func WithoutPictureNotes(text string) string {
	if !strings.Contains(text, "[Image") {
		return text
	}
	return strings.TrimSpace(pictureMark().ReplaceAllString(pictureNote().ReplaceAllString(text, ""), ""))
}
