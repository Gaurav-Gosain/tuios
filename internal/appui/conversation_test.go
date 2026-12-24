package appui

import (
	"slices"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func kinds(bs []Block) []BlockKind {
	var out []BlockKind
	for _, b := range bs {
		out = append(out, b.Kind)
	}
	return out
}

// TestConversationBlocks: a result joins its call though it comes in a
// later page, only the newest task list shows, and a block keeps its key
// as entries join it from either side.
func TestConversationBlocks(t *testing.T) {
	var c Conversation
	call := func(id string) Entry {
		return Entry{ID: id, Role: transcriptview.RoleAssistant, Kind: transcriptview.KindToolCall, Tool: "Bash", ToolID: "t" + id, Status: transcriptview.StatusRunning}
	}
	c.Take(Page{Cursor: "c", Older: "o", Entries: []Entry{
		call("4"),
		{ID: "5", Role: transcriptview.RoleAssistant, Kind: transcriptview.KindTodos, Todos: []transcriptview.Todo{{Text: "old"}}},
		{ID: "6", Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "words"},
	}})
	key := c.Blocks()[0].Key
	c.Take(Page{Cursor: "d", Entries: []Entry{
		{ID: "6", Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "more words"},
		{ID: "7", Role: transcriptview.RoleTool, Kind: transcriptview.KindToolResult, ToolID: "t4", Status: transcriptview.StatusError, Text: "no"},
		{ID: "8", Role: transcriptview.RoleAssistant, Kind: transcriptview.KindTodos, Todos: []transcriptview.Todo{{Text: "new"}}},
	}})
	c.TakeOlder(Page{Entries: []Entry{
		{ID: "1", Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "go"},
		call("3"), call("4"),
	}})
	bs := c.Blocks()
	if got, want := kinds(bs), []BlockKind{BlockPrompt, BlockWork, BlockProse, BlockTodos}; !slices.Equal(got, want) {
		t.Fatalf("blocks %v, want %v", got, want)
	}
	if w := bs[1]; w.Key != key || len(w.Steps) != 2 || w.Failed() != 1 {
		t.Errorf("the tool calls: key %q (was %q), %d steps, %d failed", w.Key, key, len(w.Steps), w.Failed())
	}
	if bs[2].Entry.Text != "more words" || bs[3].Entry.Todos[0].Text != "new" {
		t.Errorf("a repeated entry or an older task list stays: %+v", bs[2:])
	}
	if c.Cursor() != "d" || c.Older() != "" {
		t.Errorf("cursors %q and %q", c.Cursor(), c.Older())
	}
	c.Take(Page{Reset: true, Cursor: "z", Entries: []Entry{{ID: "x", Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "again"}}})
	if len(c.Entries) != 1 || c.Cursor() != "z" {
		t.Errorf("a reset keeps %d entries", len(c.Entries))
	}
}

// TestMarkTellsWhenToRead: growth marks only its own pane, and a stream
// that opens again marks every pane, since what it missed is not told.
func TestMarkTellsWhenToRead(t *testing.T) {
	m := NewModel(nil, nil)
	m.Apply(dc.Event{Type: dc.WatchUp})
	one, two := m.State().Mark("one"), m.State().Mark("two")
	if m.Apply(dc.Event{Type: dc.EventTranscript, Window: "one"}) != 0 {
		t.Error("a line in a conversation makes the app read every list again")
	}
	if st := m.State(); st.Mark("one") == one || st.Mark("two") != two {
		t.Errorf("marks %d and %d after pane one grew, were %d and %d", st.Mark("one"), st.Mark("two"), one, two)
	}
	one = m.State().Mark("one")
	m.Apply(dc.Event{Type: dc.WatchUp})
	if st := m.State(); st.Mark("one") == one || st.Mark("two") == two {
		t.Error("a stream that opens again does not mark the panes")
	}
}
