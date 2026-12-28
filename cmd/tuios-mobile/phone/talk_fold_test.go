package phone

import (
	"fmt"
	"strings"
	"testing"
)

// TestLongMessageFolds: a message of 60 lines shows its start and Show all, and
// one of 14 lines shows whole. A touch opens the long one and closes it again.
func TestLongMessageFolds(t *testing.T) {
	lines := func(name string, n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "%s %d\n", name, i+1)
		}
		return strings.TrimSpace(b.String())
	}
	for _, text := range []string{lines("line", 60), strings.Repeat("a log of the build, ", 120)} {
		r := openTalk(t, 6, 393, 852, func(b *talkBack) {
			b.entries[4].Role, b.entries[4].Text = "user", text
		})
		high := func() float32 {
			t.Helper()
			for _, n := range r.AccessAll() {
				if strings.HasPrefix(n.Name, text[:12]) {
					return n.UnclippedBounds.H
				}
			}
			t.Fatalf("no message: %q", r.Texts())
			return 0
		}
		line := font.Body.Line
		if h := high(); h < 11*line || h > 15*line {
			t.Fatalf("a folded message is %.1f lines high", h/line)
		}
		r.tap("Show all")
		if h := high(); h < 20*line {
			t.Fatalf("an open message is %.1f lines high", h/line)
		}
		r.scroll(4000)
		r.tap("Show less")
		if h := high(); h > 15*line {
			t.Fatalf("a closed message is %.1f lines high", h/line)
		}
	}
	r := openTalk(t, 6, 393, 852, func(b *talkBack) {
		b.entries[4].Role, b.entries[4].Text = "user", lines("line", 14)
	})
	if r.HasText("Show all") {
		t.Fatal("a message of 14 lines has a fold")
	}
}
