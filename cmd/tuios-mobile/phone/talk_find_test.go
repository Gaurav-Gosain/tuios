package phone_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestFindInConversation(t *testing.T) {
	const target = "Part 31. Look at the parser again."
	for _, d := range []device{anIPhone, aTablet} {
		t.Run(d.name, func(t *testing.T) {
			r := openBilling(t, d, 1, func(b *phonetest.Backend) {
				b.Talks["w4"] = appui.Page{Entries: phonetest.CountedTalk(150), Cursor: "end"}
			})
			r.a.Hooks.Copy = r.SetClipboard
			r.tap("Conversation menu")
			r.tap("Find in conversation")
			r.Type("PART 31.")
			r.waits(target)
			r.tap(target)
			r.settle()
			r.hides("Search messages")
			p := r.box(target)
			if p.Y < 0 || p.Y > d.h-100 {
				t.Fatalf("message at %v", p)
			}
			r.hold(ui.Point{X: p.X + 12, Y: p.Y + 8})
			r.tap("Select")
			r.settle()
			p = r.box(target)
			start := ui.Point{X: p.X + 1, Y: p.Y + 10}
			r.Drag(start, ui.Point{X: start.X + 64, Y: start.Y})
			r.tap("Copy")
			got := r.Clipboard()
			if got == "" || got == target || !strings.Contains(target, got) {
				t.Fatalf("copied %q", got)
			}
		})
	}
}
