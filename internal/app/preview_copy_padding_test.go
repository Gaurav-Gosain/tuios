package app

import (
	"strings"
	"testing"
)

func TestPreviewCopySkipsWrapPaddingBeforeWideGlyph(t *testing.T) {
	for _, line := range []string{"ab界c", "ab 界c"} {
		q := newQuickLookCopy([]string{line, "next"}, 3, 2, false)
		var b strings.Builder
		q.Text().AppendScrollbackSelection(&b, 0, 0, 1, -1)
		if got := b.String(); got != line+"\n" {
			t.Errorf("copied %q as %q", line, got)
		}
		onScreen := newQuickLookCopy([]string{line}, 3, 2, false)
		if onScreen.Text().RowPadded(0) != (line == "ab界c") {
			t.Errorf("wrong padding on screen for %q", line)
		}
	}
}
