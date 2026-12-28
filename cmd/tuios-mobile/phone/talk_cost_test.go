package phone

import (
	"strconv"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func chatPage(n int) appui.Page {
	entries := make([]appui.Entry, n)
	for i := range entries {
		role := transcriptview.RoleUser
		if i%2 == 1 {
			role = transcriptview.RoleAssistant
		}
		entries[i] = appui.Entry{ID: strconv.Itoa(i), Role: role, Kind: transcriptview.KindText, Text: "Check the results."}
	}
	return appui.Page{Entries: entries, Cursor: "end"}
}

func BenchmarkOpenChat300(b *testing.B) {
	page := chatPage(300)
	b.ReportAllocs()
	for b.Loop() {
		c := &talk{}
		c.conv.Take(page)
		c.turns(false, false)
	}
}

func BenchmarkChatRefresh300(b *testing.B) {
	a, c := &App{}, &talk{}
	a.takeTalk(c, chatPage(300), "", "")
	c.turns(false, false)
	b.ReportAllocs()
	for b.Loop() {
		a.takeTalk(c, appui.Page{Cursor: "next"}, "end", "")
		c.turns(false, false)
	}
}

func TestChatRefreshKeepsRows(t *testing.T) {
	a, c := &App{}, &talk{}
	a.takeTalk(c, chatPage(300), "", "")
	rows := c.turns(false, false)
	a.takeTalk(c, appui.Page{Cursor: "next"}, "end", "")
	next := c.turns(false, false)
	if c.takes != 2 || c.rowRevision != 1 {
		t.Fatal("An empty reply must finish the read and keep the row revision.")
	}
	if c.conv.Cursor() != "next" || len(next) != len(rows) || &rows[0] != &next[0] {
		t.Fatal("An empty update must advance the cursor and keep the rows.")
	}
	if len(c.marks.keys) != 150 || c.marks.rows[149] != 447 {
		t.Fatal("The last mark must point to the last user message.")
	}
	a.takeTalk(c, appui.Page{Reset: true}, "next", "")
	if len(c.turns(false, false)) != 0 || len(c.marks.keys) != 0 {
		t.Fatal("An empty reset must clear the rows.")
	}
}

func TestTextAnswerAllocations(t *testing.T) {
	page := chatPage(2)
	c := &talk{at: make(map[string]*talkRow)}
	c.conv.Take(page)
	answer := c.conv.Blocks()[1:]
	m := rowMaker{t: c, rows: make([]turn, 0, 2)}
	n := testing.AllocsPerRun(100, func() {
		m.rows = m.rows[:0]
		m.turn(answer, false)
	})
	if len(m.rows) != 2 || m.rows[0].kind != rowProse || m.rows[1].kind != rowFoot {
		t.Fatal("The answer must have text and a footer.")
	}
	if n > 2 {
		t.Fatalf("A text answer made %.0f allocations.", n)
	}
	m.works = true
	m.rows = m.rows[:0]
	m.turn(answer, true)
	if len(m.rows) != 1 || m.rows[0].kind != rowProse {
		t.Fatal("An unfinished answer must show only the text.")
	}
}
