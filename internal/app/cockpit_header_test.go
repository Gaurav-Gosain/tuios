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

func TestAgentHeaderWidths(t *testing.T) {
	for _, crowded := range []bool{false, true} {
		m := inboxOS(t, zeroSettle())
		ck := &m.Inbox.ck
		counts := [ckGroups]int{ckNeeds: 1}
		want := "1 needs you"
		if crowded {
			counts = [ckGroups]int{ckNeeds: 123, ckWorking: 12, ckReview: 4, ckIdle: 7}
			ck.chip = ckNeeds + 1
			m.AttachedHost = "long-remote-machine-name"
			m.Inbox.agents.query = "build"
			m.Inbox.agents.total = 146
			want = "123 needs you"
		}
		l := m.cockpitLook()
		for w := 30; w <= 80; w++ {
			m.Width = w
			ck.groupN = counts
			ck.hits = nil
			c := new(ckCanvas).reset(w, 1, l.canvas)
			m.drawCockpitHeader(c, l, 0, 0)
			var row strings.Builder
			for x := range w {
				row.WriteString(c.cellAt(x, 0).Content)
			}
			line := row.String()
			if !strings.Contains(line, "Agents") || !strings.Contains(line, want) {
				t.Errorf("width %d lost the title or count in %q", w, line)
			}
			occupied := make([]string, w)
			labels := map[string]string{"chip:0": want, "search": "/", "new": "+"}
			for _, hit := range ck.hits {
				if hit.x0 < 0 || hit.x1 > w || hit.x1 <= hit.x0 {
					t.Fatalf("width %d has invalid bounds for %+v", w, hit)
				}
				var text strings.Builder
				for x := hit.x0; x < hit.x1; x++ {
					if occupied[x] != "" {
						t.Fatalf("width %d overlaps %s and %s in %q", w, occupied[x], hit.action, line)
					}
					occupied[x] = hit.action
					text.WriteString(c.cellAt(x, 0).Content)
				}
				if label, ok := labels[hit.action]; ok {
					if !strings.Contains(text.String(), label) {
						t.Errorf("width %d lost %q in %q", w, label, line)
					}
					delete(labels, hit.action)
				}
			}
			if len(labels) != 0 {
				t.Errorf("width %d missing %v in %q", w, labels, line)
			}
			if !crowded {
				search, create := strings.Contains(line, "Search agents"), strings.Contains(line, "New agent")
				if search && !create || w <= 40 && create || w >= 50 && !create || w == 50 && search || w == 80 && !search {
					t.Errorf("width %d has the wrong controls in %q", w, line)
				}
			}
		}
	}
}

func TestAgentHeaderSearch(t *testing.T) {
	m := approvalView(t, "list", "echo ready", 40, 24)
	m.InboxStartSelect()
	m.InboxSelectType("scratch")
	if s := drawn(m); !strings.Contains(s, "1 needs you") || !strings.Contains(s, "scratch") {
		t.Fatalf("search hides the count or the query\n%s", s)
	}
}
