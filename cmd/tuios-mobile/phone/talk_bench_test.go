package phone

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// longWork is a conversation of n steps in turns of 50.
func longWork(n int, output string) []appui.Entry {
	var entries []appui.Entry
	for i := range n {
		id := strconv.Itoa(i)
		if i%50 == 0 {
			entries = append(entries, appui.Entry{ID: "p" + id, Kind: transcriptview.KindText, Role: transcriptview.RoleUser, Text: "Check this"})
		}
		entries = append(entries,
			appui.Entry{ID: id, ToolID: id, Kind: transcriptview.KindToolCall, Tool: "Bash", Target: "make check", Status: transcriptview.StatusRunning},
			appui.Entry{ID: "r" + id, ToolID: id, Kind: transcriptview.KindToolResult, Status: transcriptview.StatusOK, Text: output})
	}
	return entries
}

func BenchmarkConversation5000(b *testing.B) {
	output := strings.Repeat("line of command output\n", 180)
	entries := longWork(5000, output)
	t := &talk{open: map[string]bool{}, opens: map[string]bool{}}
	t.conv.Take(appui.Page{Entries: entries})
	t.turns(true, false)
	page := appui.Page{Entries: entries[len(entries)-1:]}
	b.ReportAllocs()
	n := 0
	for b.Loop() {
		n++
		page.Entries[0].Text = output[:len(output)-n%2]
		t.conv.Take(page)
		t.rowRevision++
		t.turns(true, false)
	}
}

// BenchmarkScroll scrolls a short and a long conversation, all work shown. The
// long one may not cost more, as only the rows in view are made.
func BenchmarkScroll(b *testing.B) {
	for _, steps := range []int{250, 5000} {
		b.Run(strconv.Itoa(steps), func(b *testing.B) {
			r := openTalk(b, 0, 393, 852)
			t := r.talk()
			t.conv = appui.Conversation{}
			entries := longWork(steps, "ok\n")
			for i := range entries {
				if entries[i].Tool != "" {
					entries[i].Target += " part-" + entries[i].ID
				}
			}
			t.conv.Take(appui.Page{Entries: entries})
			t.rowRevision++
			for _, x := range t.turns(false, false) {
				if x.kind == rowWork {
					t.open[x.key] = true
				}
			}
			t.folds++
			r.until("the last step", func() bool {
				return r.HasText("part-"+strconv.Itoa(steps-1)) || r.HasText("Ran make check part-"+strconv.Itoa(steps-1))
			})
			b.ReportAllocs()
			n := 0
			for b.Loop() {
				n++
				dy := float32(-90)
				if n/40%2 == 1 {
					dy = 90
				}
				r.Scroll(ui.Point{X: 200, Y: 400}, 0, dy)
				r.Advance(16 * time.Millisecond)
			}
			b.StopTimer()
			if rows := len(t.rows); rows < steps {
				b.Fatalf("%d rows for %d steps", rows, steps)
			}
		})
	}
}
