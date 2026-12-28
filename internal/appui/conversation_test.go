package appui

import (
	"slices"
	"strconv"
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
	m := NewMobileModel(nil, nil)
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

func TestBlocksKeepUnchangedSteps(t *testing.T) {
	var c Conversation
	c.Take(Page{Entries: []Entry{
		{ID: "a", Kind: "tool_call", ToolID: "r", Tool: "Read", Target: "a.go", Status: "running"},
		{ID: "b", Kind: "tool_call", ToolID: "s", Tool: "Read", Target: "b.go", Status: "running"},
		{ID: "c", Kind: "text", Role: "assistant", Text: "Next"},
		{ID: "d", Kind: "tool_call", ToolID: "x", Tool: "Bash", Target: "cmd", Status: "running"},
	}})
	before := c.Blocks()
	c.Take(Page{Entries: []Entry{
		{ID: "p", Kind: "text", Role: "tool", ToolID: "r", Image: &transcriptview.Image{MediaType: "image/png"}},
		{ID: "r1", Kind: "tool_result", ToolID: "r", Text: "ok", Status: "ok"},
	}})
	after := c.Blocks()
	if len(after) != 3 || len(after[0].Images) != 1 || len(after[0].Steps[0].Images) != 1 || len(after[0].Steps[1].Images) != 0 || after[0].Steps[0].Status != "ok" {
		t.Fatal(after)
	}
	if &before[2].Steps[0] != &after[2].Steps[0] || after[1].Signature != before[1].Signature || after[0].Signature == before[0].Signature {
		t.Fatal("wrong block invalidated")
	}
	c.Take(Page{Entries: []Entry{{ID: "r1", Kind: "tool_result", ToolID: "r", Text: "no", Status: "ok"}}})
	now := c.Blocks()
	if now[0].Signature == after[0].Signature || now[0].Steps[0].Result.Text != "no" {
		t.Fatal("same length update was lost")
	}
	c.TakeOlder(Page{Entries: []Entry{{ID: "0", Kind: "tool_call", Tool: "Read", Target: "a.go"}}})
	older := c.Blocks()
	if older[0].Key != "a" || older[0].Summary() != "Read 2 files" || older[2].Signature != now[2].Signature {
		t.Fatal(older)
	}
}

func TestBlockRetryAndUpdates(t *testing.T) {
	var c Conversation
	c.Take(Page{Entries: []Entry{
		{ID: "1", Kind: "tool_call", ToolID: "a", Tool: "Bash", Target: "go test ./...", Status: "error"},
		{ID: "2", Kind: "tool_call", ToolID: "b", Tool: "Bash", Target: "go test ./...", Status: "running"},
		{ID: "3", Kind: "tool_call", ToolID: "c", Tool: "Agent", Status: "running", Helper: &transcriptview.Helper{Name: "docs"}},
	}})
	c.Blocks()
	c.Take(Page{Entries: []Entry{
		{ID: "4", Kind: "tool_result", ToolID: "b", Status: "ok"},
		{ID: "5", Kind: "helper", ToolID: "c", Helper: &transcriptview.Helper{LastStep: "Read notes"}},
		{ID: "6", Kind: "tool_result", ToolID: "c", Status: "ok", Helper: &transcriptview.Helper{State: "completed"}},
	}})
	b := c.Blocks()[0]
	turn := b.Turn()
	if h := b.Steps[2].Helper; h == nil || h.Name != "docs" || h.LastStep != "Read notes" || h.State != "completed" || turn.FixedBy[0] != 1 {
		t.Fatalf("helper %+v turn %+v", h, turn)
	}
}

func TestBlocksBeforeTheFirstPage(t *testing.T) {
	var c Conversation
	c.Blocks()
	if c.Loaded() {
		t.Fatal("looking for blocks marked an empty conversation as loaded")
	}
	c.Take(Page{Older: "page1"})
	if c.Older() != "page1" {
		t.Fatal("lost the cursor for older entries")
	}
}

func TestTurnRetryAcrossChanges(t *testing.T) {
	var c Conversation
	c.Take(Page{Entries: []Entry{
		{ID: "cmd", Kind: "tool_call", ToolID: "a", Tool: "Bash", Target: "make", Status: "error"},
		{ID: "check", Kind: "tool_call", Tool: "Read", Target: "a.go"},
		{ID: "edit", Kind: "tool_call", Tool: "Edit", Diff: &transcriptview.Diff{File: "a.go"}},
	}})
	if c.Blocks()[0].Failure != "1 failed" {
		t.Fatal("failure missing")
	}
	c.Take(Page{Entries: []Entry{
		{ID: "retry", Kind: "tool_call", ToolID: "b", Tool: "Bash", Target: "make", Status: "running"},
		{ID: "ok", Kind: "tool_result", ToolID: "b", Status: "ok"},
		{ID: "done", Kind: "text", Role: "assistant", Text: "Done"},
	}})
	turn := c.Turns(true)[0]
	if !turn.Folds() || turn.FixedBy[0] != 3 || c.Blocks()[0].Failure != "1 failed, then fixed" {
		t.Fatal(turn)
	}
}

func TestFailureInfo(t *testing.T) {
	var c Conversation
	c.Take(Page{Entries: []Entry{
		{ID: "first", Kind: "tool_call", ToolID: "a", Tool: "Bash", Target: "make"},
		{ID: "bad", Kind: "tool_result", ToolID: "a", Status: "error", Text: "starting\nerror: missing file\ntrace"},
		{ID: "edit", Kind: "tool_call", Tool: "Edit", Diff: &transcriptview.Diff{File: "a.go"}},
	}})
	if line, fixed := c.FailureInfo(&c.Blocks()[0].Steps[0]); line != "error: missing file" || fixed {
		t.Fatal(line, fixed)
	}
	c.Take(Page{Entries: []Entry{
		{ID: "retry", Kind: "tool_call", ToolID: "b", Tool: "Bash", Target: "make", Status: "running"},
		{ID: "ok", Kind: "tool_result", ToolID: "b", Status: "ok"},
	}})
	blocks := c.Blocks()
	if line, fixed := c.FailureInfo(&blocks[0].Steps[0]); line != "error: missing file" || !fixed {
		t.Fatal(line, fixed)
	}
	if line, fixed := c.FailureInfo(&blocks[2].Steps[0]); line != "" || fixed {
		t.Fatal(line, fixed)
	}
}

func TestTextBlockAllocations(t *testing.T) {
	page := Page{Entries: make([]Entry, 300)}
	for i := range page.Entries {
		page.Entries[i] = Entry{ID: strconv.Itoa(i), Kind: transcriptview.KindText, Role: transcriptview.RoleAssistant, Text: "Check the change."}
	}
	var c Conversation
	c.Take(page)
	n := testing.AllocsPerRun(10, func() {
		c.built, c.blocks = false, nil
		if len(c.Blocks()) != len(page.Entries) {
			t.Fatal("Each message needs one block.")
		}
	})
	if n > 3 {
		t.Fatalf("Building 300 text blocks made %.0f allocations. Check the initial capacity.", n)
	}
}
