package app

import (
	"image/color"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestTheHeaderDotIsQuietAtZero: the dot beside "0 needs you" has the quiet ink
// of the idle mark, and the ink that asks for attention from one on.
//
// Negative control: with the zero case removed from drawCockpitHeader, the dot
// asks for attention with nothing to answer.
func TestTheHeaderDotIsQuietAtZero(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	pal := m.cockpitLook().pal
	for want, items := range map[string][]session.AttentionItem{
		"0 needs you": nil,
		"1 needs you": {item("1", session.AttentionApproval, "work", "w-9", "Bash command", 1)},
	} {
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: items})
		m.OpenInbox("")
		m.renderInbox()
		c := m.Inbox.ck.canvas
		found := false
		for y := range c.h {
			var line strings.Builder
			for x := range c.w {
				if cell := c.cellAt(x, y); cell != nil {
					line.WriteString(cell.Content)
				}
			}
			if !strings.Contains(line.String(), want) {
				continue
			}
			found = true
			x := 0
			for c.cellAt(x, y).Content != want[:1] {
				x++
			}
			ink := pal.FgMute
			if len(items) > 0 {
				ink = pal.Attention
			}
			if got := c.cellAt(x-2, y); got.Content == " " || !sameInk(got.Style.Fg, ink) {
				t.Errorf("%s: the mark is %q in %v, want %v", want, got.Content, got.Style.Fg, ink)
			}
			break
		}
		if !found {
			t.Errorf("the header does not say %q", want)
		}
	}
}

func sameInk(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == b
	}
	r, g, bl, _ := a.RGBA()
	r2, g2, b2, _ := b.RGBA()
	return r>>8 == r2>>8 && g>>8 == g2>>8 && bl>>8 == b2>>8
}
