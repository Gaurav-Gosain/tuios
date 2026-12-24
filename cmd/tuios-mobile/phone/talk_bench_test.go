package phone

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func BenchmarkConversation5000(b *testing.B) {
	output := strings.Repeat("line of command output\n", 180)
	var entries []appui.Entry
	for i := range 5000 {
		id := strconv.Itoa(i)
		if i%50 == 0 {
			entries = append(entries, appui.Entry{ID: "p" + id, Kind: transcriptview.KindText, Role: transcriptview.RoleUser, Text: "Check this"})
		}
		entries = append(entries,
			appui.Entry{ID: id, ToolID: id, Kind: transcriptview.KindToolCall, Tool: "Bash", Target: "make check", Status: transcriptview.StatusRunning},
			appui.Entry{ID: "r" + id, ToolID: id, Kind: transcriptview.KindToolResult, Status: transcriptview.StatusOK, Text: output})
	}
	var t talk
	t.conv.Take(appui.Page{Entries: entries})
	t.turns(true, false)
	page := appui.Page{Entries: entries[len(entries)-1:]}
	b.ReportAllocs()
	n := 0
	for b.Loop() {
		n++
		page.Entries[0].Text = output[:len(output)-n%2]
		t.conv.Take(page)
		t.takes++
		t.turns(true, false)
	}
}
