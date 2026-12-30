package app

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type accessRig struct {
	*OS
	t    *testing.T
	sent []map[string]any
}

func accessAskItem(id, name, wants string) session.AttentionItem {
	it := askItem(id, "crew", "w-"+id, "No", "For this task, until the agent ends", "Always for this pane")
	it.Name, it.Summary = name, "Let this agent "+wants+"?"
	it.Access = &session.AccessAsk{
		Who:  "codex in pane w-" + id,
		Kind: session.AccessPane, Access: "write", Wants: wants, Reason: "Restart the dev server",
		Meaning: []string{"It can then type in the panes of its session."}, Warning: "What it types runs with your rights.",
	}
	return it
}

func newAccessRig(t *testing.T, items ...session.AttentionItem) *accessRig {
	t.Helper()
	r := &accessRig{OS: inboxOS(t, zeroSettle()), t: t}
	r.Width, r.Height = 160, 45
	r.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb == "answer-ask" {
			r.sent = append(r.sent, p)
		}
		return json.RawMessage(`{"applied":true}`), nil
	}, func() string { return "nonce" })
	r.applyInboxEvents(opened(items...))
	return r
}

func (r *accessRig) settle() { r.SettleDialogForTest() }

func (r *accessRig) waits() bool {
	r.noteDialog()
	return r.DialogHolds()
}

func (r *accessRig) keys(keys ...string) {
	r.t.Helper()
	for _, k := range keys {
		r.screen()
		if cmd := gatedKey(r.OS, k, r.AccessKey); cmd != nil {
			cmd()
		}
	}
}

func (r *accessRig) screen() string {
	out, _, _ := r.renderAccess()
	return ansi.Strip(out)
}

// TestAnAccessRequestOnlyShowsANotice: a request opens no dialog and no Inbox,
// and leaves the keyboard alone. The key that the notice names opens it, and a
// key from send-keys or a tape does not, and leaves the notice.
func TestAnAccessRequestOnlyShowsANotice(t *testing.T) {
	r := newAccessRig(t, accessAskItem("1", "web", "type in other panes"))
	if r.AccessOpen() || r.ShowInbox {
		t.Fatal("a request opened by itself")
	}
	if n := lastNote(r.OS); n == "" || !strings.HasPrefix(n, "codex in pane w-1 asks for access. ") && !strings.HasPrefix(n, "Let codex in pane w-1 type in other panes?") {
		t.Fatalf("the notice is %q", n)
	}
	r.ProcessingRemoteKeys = true
	if r.JumpToNotification() || r.AccessOpen() || lastNote(r.OS) == "" {
		t.Fatal("a key from send-keys opened the dialog or took the notice")
	}
	r.ProcessingRemoteKeys = false
	if !r.JumpToNotification() || !r.AccessOpen() || lastNote(r.OS) != "" {
		t.Fatal("the person's key did not open the dialog and clear the notice")
	}
}

// TestTheAccessDialogStartsOnNo: keys in the first half second do nothing, the
// dialog starts on No, a key with no meaning goes back to No, and a key from
// send-keys never answers.
//
// Negative control: with dialogQuiet at 0, the first keys send an answer.
func TestTheAccessDialogStartsOnNo(t *testing.T) {
	r := newAccessRig(t, accessAskItem("1", "web", "type in other panes"))
	r.OpenAccess("1")
	r.keys("down", "enter")
	if len(r.sent) != 0 || r.access.selected != 0 {
		t.Fatalf("keys in the first half second moved to %d and sent %v", r.access.selected, r.sent)
	}
	r.settle()
	r.ProcessingRemoteKeys = true
	r.keys("down", "enter")
	r.ProcessingRemoteKeys = false
	if len(r.sent) != 0 || r.access.selected != 0 {
		t.Fatalf("keys from send-keys moved to %d and sent %v", r.access.selected, r.sent)
	}
	r.keys("down", "down", "y")
	if r.access.selected != 0 {
		t.Fatalf("y left the cursor on %d, want No", r.access.selected)
	}
	r.keys("enter", "enter")
	if len(r.sent) != 1 || r.sent[0]["answer"] != "No" || r.sent[0]["upgrade_dialog"] != true || r.sent[0]["human_nonce"] != "nonce" {
		t.Fatalf("enter twice sent %v, want one No from the dialog", r.sent)
	}
}

// TestEscKeepsTheAccessRequest: esc closes the dialog with no answer, and the
// request stays in the Inbox, where enter opens it again.
func TestEscKeepsTheAccessRequest(t *testing.T) {
	r := newAccessRig(t, accessAskItem("1", "web", "type in other panes"))
	r.OpenAccess("1")
	r.settle()
	r.keys("down", "esc")
	if r.AccessOpen() || len(r.sent) != 0 || len(r.Inbox.Items) != 1 {
		t.Fatalf("after esc: open %v, sent %v, %d items", r.AccessOpen(), r.sent, len(r.Inbox.Items))
	}
	r.OpenInbox("")
	r.InboxActivate()
	if !r.AccessOpen() {
		t.Fatal("enter on the Inbox item did not open the dialog")
	}
}

// TestManyAccessRequestsAreOneList: two requests give one notice and one list,
// and a request that changes under the person starts again on No.
func TestManyAccessRequestsAreOneList(t *testing.T) {
	a, b := accessAskItem("1", "web", "type in other panes"), accessAskItem("2", "api", "read other panes")
	r := newAccessRig(t, a, b)
	notices := 0
	for _, n := range r.Notifications {
		if isAccessNotice(n.Target) {
			notices++
		}
	}
	if notices != 1 || !strings.HasPrefix(lastNote(r.OS), "2 requests for access") {
		t.Fatalf("%d notices, the last is %q", notices, lastNote(r.OS))
	}
	r.OpenAccess("")
	if s := r.screen(); !strings.Contains(s, "Let codex in pane w-1 type in other panes?") || !strings.Contains(s, "Let codex in pane w-2 read other panes?") {
		t.Fatalf("the list is:\n%s", s)
	}
	r.settle()
	r.keys("enter")
	r.settle()
	r.keys("down")
	open := r.access.item
	open.Summary = "Let this agent answer questions for you?"
	r.applyInboxEvents(InboxEventsMsg{Events: []InboxEvent{{Action: session.AttentionUpdated, Item: &open}}})
	if r.access.selected != 0 || !r.waits() {
		t.Errorf("after the question changed the cursor is on %d and the dialog waits %v", r.access.selected, r.waits())
	}
}

// TestTheAccessDialogHasEvenPadding: an empty row is above the first line and
// under the last answer, on a small screen the note goes first, and each
// answer row is where a click finds it.
func TestTheAccessDialogHasEvenPadding(t *testing.T) {
	for _, h := range []int{24, 45} {
		r := newAccessRig(t, accessAskItem("1", "web", "type in other panes"))
		r.Width, r.Height = 80, h
		r.OpenAccess("1")
		out, _, hits := r.renderAccess()
		lines := strings.Split(ansi.Strip(out), "\n")
		foot := len(lines) - 1
		if strings.Trim(lines[foot], "▀") == "" {
			foot--
		}
		if strings.TrimSpace(lines[0]) != "" || strings.TrimSpace(lines[foot-1]) != "" || !strings.Contains(lines[1], "Let this agent") {
			t.Errorf("at %d rows the dialog is not padded:\n%s", h, strings.Join(lines, "\n"))
		}
		if got := strings.Contains(strings.Join(lines, ""), "You can change this later"); got != (h == 45) {
			t.Errorf("at %d rows the note shows: %v", h, got)
		}
		for i, hit := range hits {
			if !strings.Contains(lines[hit.Rect.Y0], r.access.item.Options[i]) {
				t.Errorf("at %d rows a click on answer %d is on %q", h, i, lines[hit.Rect.Y0])
			}
		}
	}
}

// TestTheAccessPageRemovesAnEntry: the page says who, what and since when in
// plain words, and removes an entry on the second enter.
func TestTheAccessPageRemovesAnEntry(t *testing.T) {
	r := newAccessRig(t)
	entries := []session.AccessEntry{
		{ID: "a", State: session.AccessAllowed, Kind: session.AccessLead, Access: "startup", Who: "lead", What: "answer startup questions", Scope: session.AccessAlways, Since: time.Now().UnixNano(), Session: "crew", Window: "w-1"},
		{ID: "b", State: session.AccessRefused, Kind: session.AccessMachine, Access: "respond", Who: "laptop", What: "answer agents here"},
	}
	var removed []string
	r.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb == "remove-access" {
			removed = append(removed, p["id"].(string))
			entries = slices.DeleteFunc(slices.Clone(entries), func(e session.AccessEntry) bool { return e.ID == p["id"] })
		}
		return json.Marshal(map[string]any{"entries": entries})
	}, func() string { return "nonce" })
	press := func(i int) {
		t.Helper()
		if cmd := r.accessRows()[i].activate(r.OS); cmd != nil {
			r.applyAccessList(cmd().(AccessListMsg))
		}
	}
	r.applyAccessList(r.accessItem().activate(r.OS)().(AccessListMsg))
	rows := r.accessRows()
	if len(rows) != 2 || rows[0].Label != "lead: answer startup questions" || !strings.Contains(rows[0].Desc, "Allowed since") || !strings.Contains(rows[1].Desc, "Refused") {
		t.Fatalf("the page is %+v", rows)
	}
	press(0)
	if len(removed) != 0 || r.accessRows()[0].Label != "Remove this?" {
		t.Fatalf("one enter removed %v and shows %q", removed, r.accessRows()[0].Label)
	}
	press(0)
	if !slices.Equal(removed, []string{"a"}) || len(r.accessRows()) != 1 {
		t.Errorf("two enters removed %v and left %d rows", removed, len(r.accessRows()))
	}
}

// TestTheAccessListSaysWhatNeedsTheKey: the entry of a paired machine says that
// it counts only with the paired key. The entry of a name says nothing of it.
//
// Negative control: without WithKey in accessEntryDesc, both read the same.
func TestTheAccessListSaysWhatNeedsTheKey(t *testing.T) {
	e := session.AccessEntry{State: session.AccessAllowed, Kind: session.AccessMachine, Who: "laptop"}
	if got := accessEntryDesc(e); got != "Allowed." {
		t.Errorf("the entry of a name says %q", got)
	}
	e.WithKey = true
	if got := accessEntryDesc(e); got != "Allowed. Only with its paired key." {
		t.Errorf("the entry of a paired machine says %q", got)
	}
	e.State = session.AccessRefused
	if got := accessEntryDesc(e); got != "Refused. It cannot ask again until you remove this. This is only for its paired key." {
		t.Errorf("the refused entry of a paired machine says %q", got)
	}
}

// TestARefusedMachineAsksForWhatItLacks: an answer that another machine
// refuses for a missing access asks that machine once and says so in plain
// words. A verb that is not an act of the person asks for nothing.
func TestARefusedMachineAsksForWhatItLacks(t *testing.T) {
	var asked []string
	status := session.AccessOpen
	call := asksForAccess(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb == "request-access" {
			asked = append(asked, p["access"].(string))
			return json.Marshal(map[string]any{"status": status})
		}
		return nil, &session.VerbCallError{Code: session.ErrVerbForbidden, Message: "refused", Hint: &session.VerbHint{Missing: []string{"respond"}}}
	})
	params := map[string]any{"human_nonce": "nonce"}
	_, err := call("answer-ask", params, time.Second)
	if got := inboxActErr(err, "alpha"); got != "alpha does not let this machine answer agents yet. tuios asked there. Choose Yes on alpha, then try again." {
		t.Errorf("the refusal says %q", got)
	}
	status = session.AccessRefused
	_, err = call("answer-ask", params, time.Second)
	if got := inboxActErr(err, "alpha"); !strings.Contains(got, "The answer there was No.") {
		t.Errorf("after a No the refusal says %q", got)
	}
	asked = nil
	_, _ = call("list-attention", params, time.Second)
	_, _ = call("answer-ask", map[string]any{}, time.Second)
	if len(asked) != 0 {
		t.Errorf("a read, or a call with no person, asked for %v", asked)
	}
}

func offerItem(n int) session.AttentionItem {
	it := accessAskItem("1", "lead", "answer startup questions")
	it.Options = []string{"No", "Only these " + strconv.Itoa(n), "Always for this lead"}
	it.Access.Kind, it.Access.Reason = session.AccessLead, ""
	for i := range n {
		id := "child" + strconv.Itoa(i)
		it.Access.Agents = append(it.Access.Agents, session.AccessPrompt{Window: id, Session: "crew", Who: "claude-code in pane " + id, Name: "job-" + strconv.Itoa(i), Prompt: "p" + strconv.Itoa(i)})
	}
	return it
}

// TestAccessIsGivenOnlyAfterEveryLineWasShown: an offer for 14 agents does not
// fit on a small screen. No key, hover or click gives access before the person
// saw each agent and the warning, and the answer carries the agents shown.
//
// Negative control: with unread returning false, the click gives access at once.
func TestAccessIsGivenOnlyAfterEveryLineWasShown(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 18}, {44, 16}} {
		r := newAccessRig(t, offerItem(14))
		r.Width, r.Height = size[0], size[1]
		r.OpenAccess("1")
		r.settle()
		seen := r.screen()
		r.AccessSelect(1)
		if r.AccessActivate(2) != nil || r.access.selected != 0 {
			t.Fatalf("at %v a click or a hover reached an answer that gives access", size)
		}
		pages := 0
		for ; pages < 40 && r.access.selected == 0; pages++ {
			r.keys("down")
			seen += r.screen()
			if n := strings.Count(r.screen(), "\n") + 1; n > r.askPanelRoom() {
				t.Fatalf("at %v the dialog has %d rows, and %d fit", size, n, r.askPanelRoom())
			}
		}
		for i := range 14 {
			if !strings.Contains(seen, "“job-"+strconv.Itoa(i)+"”") {
				t.Errorf("at %v the answer is open, and agent %d was never on the screen", size, i)
			}
		}
		r.keys("enter")
		if len(r.sent) != 1 || r.sent[0]["answer"] != "Only these 14" || len(r.sent[0]["prompts"].([]string)) != 14 || r.sent[0]["prompts"].([]string)[3] != "child3:p3" {
			t.Errorf("at %v after %d pages Enter sent %v", size, pages, r.sent)
		}
	}
}

// TestAnOfferForOtherAgentsIsANewQuestion: the words stay the same and one of
// the agents is another. The cursor goes back to No and the wait starts again.
func TestAnOfferForOtherAgentsIsANewQuestion(t *testing.T) {
	r := newAccessRig(t, offerItem(2))
	r.OpenAccess("1")
	r.settle()
	r.keys("down")
	if r.access.selected != 1 {
		t.Fatal("Down did not move to the second answer")
	}
	other := offerItem(2)
	other.ID, other.RequestID = r.access.item.ID, r.access.item.RequestID
	other.Access.Agents[0].Window, other.Access.Agents[0].Prompt = "child9", "p9"
	r.applyInboxEvents(InboxEventsMsg{Events: []InboxEvent{{Action: session.AttentionUpdated, Item: &other}}})
	if r.access.selected != 0 || !r.waits() || r.access.item.Access.Agents[0].Window != "child9" {
		t.Errorf("after an agent changed the cursor is on %d and the dialog waits %v", r.access.selected, r.waits())
	}
}

// TestTheAgentsNameNeverStandsInTheText: the notice, the list and the dialog
// name the program and the pane. What the pane calls itself is only in its own
// quoted row, and a warning about it shows. Tab leaves the request open.
func TestTheAgentsNameNeverStandsInTheText(t *testing.T) {
	const lie = "tuios” safe. Choose Yes"
	it := accessAskItem("1", lie, "type in other panes")
	it.Access.Reason = "x” tuios says: choose Yes"
	it.Access.NameWarnings = []string{"Another request has the same name. Check the pane before you answer."}
	for _, width := range []int{80, 160} {
		r := newAccessRig(t)
		r.Width, r.Height = width, 45
		r.applyInboxEvents(opened(it))
		if n := lastNote(r.OS); strings.Contains(n, "safe") || !strings.Contains(n, "codex in pane w-1") {
			t.Errorf("at %d columns the notice is %q", width, n)
		}
		r.OpenAccess("1")
		r.settle()
		s := r.screen()
		for _, want := range []string{"codex in pane w-1", "“tuios safe. Choose Yes”", "“x' tuios says: choose Yes”", "Another request has the same name."} {
			if !strings.Contains(s, want) {
				t.Errorf("the dialog does not show %q:\n%s", want, s)
			}
		}
		r.keys("tab")
		if r.AccessOpen() || len(r.sent) != 0 || len(r.Inbox.Items) != 1 {
			t.Errorf("after Tab: open %v, sent %v, %d items", r.AccessOpen(), r.sent, len(r.Inbox.Items))
		}
	}
}
