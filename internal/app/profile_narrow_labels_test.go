package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestSimpleProfileNarrowLabels(t *testing.T) {
	useTempConfig(t)
	for _, width := range []int{10, 11, 12, 13, 24} {
		m := newNarrowOS(t, width, 10)
		key := config.ProfileOverride{Path: []string{"appearance", "focus_follows_mouse"}, Label: "Focus follows the mouse"}
		m.handleSimpleOverrides(simpleOverridesMsg{overrides: []config.ProfileOverride{key}})
		var shown []string
		for range 64 {
			frame, geo, _ := m.renderSimpleAsk()
			lines := strings.Split(ansi.Strip(frame), "\n")
			p := m.simpleAsk.pager
			if shown == nil {
				shown = make([]string, p.total)
			}
			for j := 0; j < p.page; j++ {
				row := lines[geo.BodyY+1+j]
				shown[p.scroll+j] = strings.TrimSpace(ansi.Cut(row, 1, ansi.StringWidth(row)-1))
			}
			if !p.unread() {
				break
			}
			m.SimpleAskKey("pgdown")
		}
		if m.simpleAsk.pager.unread() {
			t.Errorf("Width %d never reached the last page.", width)
			continue
		}
		text := strings.Join(shown, "")
		if !strings.Contains(text, key.Key()) || !strings.Contains(text, "remove") {
			t.Errorf("Width %d treated clipped lines as read. Got %q.", width, text)
		}
	}
}
