package app

import (
	"errors"
	"io"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/hostinput"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestWindowStateKeepsFullDraftListAndOpenReply(t *testing.T) {
	before, _ := replyOS(t)
	before.OpenInbox("")
	for i := range inboxReplyDraftsMax {
		id := strconv.Itoa(i)
		draft := before.replyComposer("", true)
		draft.Insert("kept "+id, false)
		before.keepInboxDraft("here", id, draft)
	}
	if !before.openInboxReply("here", "w-2", "worker", "", false) {
		t.Fatal("reply did not open")
	}
	before.InboxReplyType("active")
	after, _ := replyOS(t)
	after.TakeWindowState(before.WindowState())
	if after.taken == nil || after.taken.reply == nil {
		t.Fatal("missing open reply")
	}
	after.openTakenReply(after.taken.reply)
	if ed := after.Inbox.reply.editor; ed == nil || ed.comp.Text() != "active" {
		t.Error("lost the open reply")
	}
	for i := range inboxReplyDraftsMax {
		id := strconv.Itoa(i)
		if draft := after.takeInboxDraft("here", id); draft == nil || draft.Text() != "kept "+id {
			t.Errorf("lost draft %s", id)
		}
	}
}

func TestWindowInputWaitsForRestoredReply(t *testing.T) {
	before, _ := replyOS(t)
	before.OpenInbox("")
	if !before.openInboxReply("here", "w-2", "worker", "", false) {
		t.Fatal("reply did not open")
	}
	before.InboxReplyType("draft")
	after, _ := replyOS(t)
	after.TakeWindowState(before.WindowState())
	src, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	defer writer.Close()
	const keys = "next"
	if _, err := writer.WriteString(keys); err != nil {
		t.Fatal(err)
	}
	in, err := hostinput.NewPaused(src, nil, hostinput.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	after.StartWindowInput(in)
	buf := make([]byte, len(keys))
	if err := in.File().SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if n, err := in.File().Read(buf); n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read %d bytes before the editor opened: %v", n, err)
	}
	after.taken.until = time.Time{}
	after.stepTaken()
	if !after.InboxReplyOpen() {
		t.Fatal("the editor did not open")
	}
	if err := in.File().SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(in.File(), buf); err != nil || string(buf) != keys {
		t.Fatalf("read %q after the editor opened: %v", buf, err)
	}
}

func TestWindowStateKeepsMarksOutsideCopyMode(t *testing.T) {
	before := newTestOS(newTestWindow(t, "reading", 60, 14))
	before.Windows = append(before.Windows, newTestWindow(t, "typing", 60, 14))
	for i, w := range before.Windows {
		w.EnterCopyMode()
		w.CopyMode.Marks = map[rune]terminal.Position{'a': {X: 1, Y: 2 + i}}
	}
	before.Windows[1].ExitCopyMode()
	after := newTestOS(newTestWindow(t, "typing", 60, 14))
	after.Windows = append(after.Windows, newTestWindow(t, "reading", 60, 14))
	after.TakeWindowState(before.WindowState())
	for i, w := range after.Windows {
		if w.InCopyMode() != (w.ID == "reading") {
			t.Errorf("pane %s changed copy mode", w.ID)
		}
		if !w.InCopyMode() {
			w.EnterCopyMode()
		}
		if got := w.CopyMode.Marks['a']; got.X != 1 || got.Y != 3-i {
			t.Errorf("pane %s restored mark a at %+v", w.ID, got)
		}
	}
}

func TestWindowStateKeepsReplyDuringSecondReconnect(t *testing.T) {
	before, _ := replyOS(t)
	before.OpenInbox("")
	if !before.openInboxReply("here", "w-2", "worker", "", false) {
		t.Fatal("reply did not open")
	}
	before.InboxReplyType("unfinished reply")
	middle, _ := replyOS(t)
	middle.TakeWindowState(before.WindowState())
	if middle.taken == nil || middle.taken.reply == nil || middle.InboxReplyOpen() {
		t.Fatal("expected a reply waiting for the agents view")
	}
	after, _ := replyOS(t)
	after.TakeWindowState(middle.WindowState())
	if after.taken == nil || after.taken.reply == nil {
		t.Fatal("second reconnect lost the pending reply")
	}
	after.taken.until = time.Time{}
	after.stepTaken()
	if ed := after.Inbox.reply.editor; ed == nil || ed.comp.Text() != "unfinished reply" || ed.window != "w-2" {
		t.Fatal("second reconnect changed the draft or target")
	}
}

func TestWindowInputKeepsFocusAcrossALateStateSync(t *testing.T) {
	r := newRig(t, 2)
	m := r.m
	m.ChooseMode(TerminalMode, ModeCauseKey)
	before := m.WindowState()
	target := m.inputTarget()

	daemon := trackDaemon(r)
	m.FocusWindow(1 - m.FocusedWindow)
	other := m.inputTarget()
	m.SyncStateToDaemon()
	daemon.waitFor(t, "the other pane to have focus", func(st *session.SessionState) bool {
		return st.FocusedWindowID == other.Pane && !r.client.PredatesOwnPush(st)
	})
	late := daemon.get()

	m.notDrawn = true
	m.TakeWindowState(before)
	m.inputHeld = true
	m.WindowDrawn()
	if got := m.inputTarget(); got != target {
		t.Fatalf("the first frame restores %v, want %v", got, target)
	}
	if err := m.ApplyStateSync(late); err != nil {
		t.Fatal(err)
	}
	if got := m.inputTarget(); got != target {
		t.Fatalf("a late update sends queued keys to %v, want %v", got, target)
	}
}

func TestReconnectRebasesMarksOutsideCopyMode(t *testing.T) {
	before := newTestOS(newTestWindow(t, "reading", 60, 14))
	w := before.Windows[0]
	if _, ok := w.Terminal.ScrollbackBase(); !ok {
		t.Skip("history has no row numbers")
	}
	fill := func(w *terminal.Window, n int) {
		w.SetScrollbackMaxLines(40)
		for i := range n {
			w.WriteOutput([]byte(strconv.Itoa(i) + "\r\n"))
		}
	}
	fill(w, 90)
	w.EnterCopyMode()
	w.CopyMode.RebaseMarks(w.TopRowNumber() - w.ScrollbackLen())
	w.CopyMode.Marks = map[rune]terminal.Position{'a': {Y: 25}, 'b': {Y: 5}}
	w.ExitCopyMode()
	for _, local := range []bool{true, false} {
		after := newTestOS(newTestWindow(t, "reading", 60, 14))
		pane := after.Windows[0]
		fill(pane, 100)
		if local {
			after.TakeWindowState(before.WindowState())
		} else {
			after.putPaneScrolls(before.paneScrolls())
		}
		after.putCopyModes(before.copyModes())
		if pane.InCopyMode() {
			t.Error("reconnect activated copy mode")
		}
		pane.EnterCopyMode()
		pane.CopyMode.RebaseMarks(pane.TopRowNumber() - pane.ScrollbackLen())
		if marks := pane.CopyMode.Marks; len(marks) != 1 || marks['a'].Y != 15 {
			t.Errorf("local %t: got %v, want only mark a on row 15", local, marks)
		}
	}
}

func TestWindowStateKeepsQueueEdit(t *testing.T) {
	before, _ := replyOS(t)
	before.Windows[1].AgentState, before.Windows[1].AgentHarness = "working", "codex"
	before.OpenInbox("")
	before.addEcho("", "here", "w-2", "worker", "codex", "old", nil, 0)
	e := before.Inbox.echoes.list[0]
	e.id, e.state = "q1", echoQueued
	before.changeEcho(e, "edit", "", "")
	if !before.InboxReplyOpen() {
		t.Fatal("The edit did not open")
	}
	before.Inbox.reply.editor.comp.ReplaceText("corrected")
	after, calls := replyOS(t)
	after.TakeWindowState(before.WindowState())
	after.openTakenReply(after.taken.reply)
	after.addEcho("", "here", "w-2", "worker", "codex", "old", nil, 0)
	restored := after.Inbox.echoes.list[0]
	restored.id, restored.n, restored.state = "q1", 2, echoQueued
	cmd := after.InboxReplySend()
	if cmd == nil {
		t.Fatal("The edit did not submit")
	}
	cmd()
	p, _ := calls.last("queue-prompt")
	if p["replace_id"] != "q1" || p["original"] != "old" || p["text"] != "corrected" {
		t.Fatalf("Expected an edit of q1, got %v", p)
	}
}
