package session

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"golang.org/x/sys/unix"
	"tuios.dev/vt"
)

func adoptQueueNotice(t *testing.T, waiting int) *Daemon {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	path, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	lf, err := ln.File()
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	dup := func(f *os.File) int {
		fd, err := unix.Dup(int(f.Fd()))
		if err != nil {
			t.Fatal(err)
		}
		return fd
	}
	f, err := os.CreateTemp(t.TempDir(), "manifest")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mw, err := newManifestWriter(f)
	if err != nil {
		t.Fatal(err)
	}
	st := &SessionState{Name: "crew", Width: 80, Height: 24, Windows: []WindowState{
		{ID: "a", Title: "same", AgentHarness: "codex", AgentState: AgentStateWorking},
		{ID: "b", Title: "same", AgentHarness: "codex", AgentState: AgentStateWorking},
	}}
	a, _ := recordingAttention()
	a.mu.Lock()
	for i := range waiting {
		id := fmt.Sprintf("waiting-%d", i)
		st.Windows = append(st.Windows, WindowState{ID: id, AgentState: AgentStateNeedsInput})
		a.upsertLocked(AttentionItem{Session: "crew", Window: id, Kind: AttentionQuestion, Summary: "Which file?"})
	}
	data := a.encodeLocked()
	a.mu.Unlock()
	dr := handoffDaemon{SocketPath: path, Listeners: map[string]int{"main": dup(lf)}, LockFD: -1, FallbackFD: -1, Attention: data, ProtocolPanes: map[string]string{"a": "codex", "b": "codex"}}
	if err := json.Unmarshal([]byte(`{"seq":1,"typed":[{"window":"a","session":"crew","at":1}],"sent":[{"id":"q1","window":"a","words":"hold","at":1}]}`), &dr.Queue); err != nil {
		t.Fatal(err)
	}
	if err := mw.json(handoffRecHeader, handoffHeader{Version: 5, Backend: vt.Backend, Sessions: 1}); err != nil {
		t.Fatal(err)
	}
	if err := mw.json(handoffRecSession, handoffSession{ID: "synthetic", State: st}); err != nil {
		t.Fatal(err)
	}
	if err := mw.json(handoffRecDaemon, dr); err != nil {
		t.Fatal(err)
	}
	if _, err := mw.finish(); err != nil {
		t.Fatal(err)
	}
	d := NewDaemon(&DaemonConfig{Version: "test", DisableAutoRestore: true, AgentDetectInterval: -1})
	t.Cleanup(d.Stop)
	if err := d.adopt(dup(f), &adoptFallback{}, nil); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestQueueNoticeCapacity(t *testing.T) {
	for _, n := range []int{0, attentionMaxItems - 1, attentionMaxItems} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			d := adoptQueueNotice(t, n)
			a := d.attention
			check := func(waiting, want int) {
				items, counts, _ := a.list(attentionQuery{})
				found := 0
				for _, it := range items {
					if strings.Contains(it.Summary, "Check the conversation") {
						found++
						if it.Window != "a" {
							t.Fatal("wrong pane", it)
						}
					}
				}
				out, err := d.verbListQueued(nil, mustJSON(map[string]string{"session": "crew", "window": "a"}))
				if err != nil {
					t.Fatal(err)
				}
				other, err := d.verbListQueued(nil, mustJSON(map[string]string{"session": "crew", "window": "b"}))
				if err != nil || strings.Contains(fmt.Sprint(other), "Check the conversation") || d.queue.count("b") != 0 {
					t.Fatal("wrong target", other, err)
				}
				view, err := d.verbListAttention(nil, mustJSON(map[string]string{"session": "crew"}))
				if err != nil {
					t.Fatal(err)
				}
				fallback, _ := view.(map[string]any)["warnings"].([]AttentionItem)
				queued, _ := out.(map[string]any)["warnings"].([]AttentionItem)
				t.Logf("waiting=%d inbox=%d warning=%d fallback=%d queued=%d", counts[AttentionQuestion], len(items), found, len(fallback), d.queue.count("a"))
				if len(fallback) != 1-want || len(queued) != 1-want || want == 0 && (fallback[0].Window != "a" || fallback[0].Summary != uncertainPrompt || queued[0].Window != "a" || queued[0].Summary != uncertainPrompt) {
					t.Error("wrong fallback in list-attention or list-queued")
				}
				if counts[AttentionQuestion] != waiting || len(items) > attentionMaxItems || found != want || d.queue.count("a") != 0 {
					t.Error("wrong Inbox or queue")
				}
			}
			if n == attentionMaxItems {
				check(n, 0)
				a.mu.Lock()
				a.closeLocked("1", AttentionClosedResolved)
				a.mu.Unlock()
				check(n-1, 1)
			} else {
				check(n, 1)
			}
		})
	}
}

func TestQueueNoticeLifecycle(t *testing.T) {
	for _, action := range []string{"open", "dismiss", "snooze", "closed pane"} {
		t.Run(action, func(t *testing.T) {
			a := adoptQueueNotice(t, 0).attention
			w := &WindowState{ID: "a", Title: "same", AgentHarness: "codex"}
			warning := openItems(t, a)[0]
			if warning.Summary != uncertainPrompt || !strings.Contains(warning.Name, "[a]") {
				t.Fatal(warning)
			}
			a.openNotice("crew", w, "Look at the pane.")
			if len(openItems(t, a)) != 2 {
				t.Fatal("ordinary notice replaced the warning")
			}
			a.noteAgentState("crew", agentEvent("a", "working", "idle", "", "", 0, 0))
			a.openQueueHeld("crew", w, mailHeldBox)
			a.openNotice("crew", w, "Temporary notice.")
			switch action {
			case "dismiss":
				if _, ok := a.dismiss(warning.ID); !ok {
					t.Fatal("cannot dismiss the warning")
				}
			case "snooze":
				a.mu.Lock()
				_, err := a.snoozeLocked(warning.ID, SnoozeUntilChange)
				a.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
			}
			a.mu.Lock()
			data := a.encodeLocked()
			a.mu.Unlock()
			b, _ := recordingAttention()
			live := func(session, id string) bool {
				return session == "crew" && (id == "b" || id == "a" && action != "closed pane")
			}
			b.loadKeeping("", live, live, data)
			all, _, _ := b.list(attentionQuery{snoozed: true})
			t.Logf("after second handoff: open=%d including snoozed=%d", len(openItems(t, b)), len(all))
			if b.needsQueueWarnings() != (action == "open" || action == "snooze") || !LocalHandoffAccepts("").QueueWarnings {
				t.Fatal("wrong reader requirement")
			}
			if action == "dismiss" || action == "closed pane" {
				if len(all) != 0 {
					t.Fatal("restored a closed warning or a temporary notice")
				}
				return
			}
			if len(all) != 1 || all[0].Window != "a" || all[0].ID != warning.ID || all[0].Summary != uncertainPrompt {
				t.Fatal("wrong notice after handoff")
			}
			if action == "snooze" {
				if len(openItems(t, b)) != 0 || all[0].SnoozedUntil != SnoozeUntilChange {
					t.Fatal("snooze did not survive")
				}
				b.mu.Lock()
				_, ok := b.wakeLocked(warning.ID)
				b.mu.Unlock()
				if !ok {
					t.Fatal("could not wake warning")
				}
			}
			if len(openItems(t, b)) != 1 {
				t.Fatal("expected one warning")
			}
		})
	}
}

func TestQueueNoticeOverflowHandoff(t *testing.T) {
	a := adoptQueueNotice(t, attentionMaxItems).attention
	a.mu.Lock()
	data := a.encodeLocked()
	a.mu.Unlock()
	b, _ := recordingAttention()
	live := func(string, string) bool { return true }
	b.loadKeeping("", live, live, data)
	check := func(want int) {
		t.Helper()
		items, counts, _, warnings := b.listWithWarnings(attentionQuery{})
		if !b.needsQueueWarnings() || len(items) != attentionMaxItems || counts[AttentionQuestion] != attentionMaxItems-want ||
			counts[AttentionNotice] != want || len(warnings) != 1-want {
			t.Fatalf("items=%d counts=%v warnings=%d", len(items), counts, len(warnings))
		}
	}
	check(0)
	b.mu.Lock()
	b.closeLocked("1", AttentionClosedResolved)
	b.mu.Unlock()
	check(1)
	b.mu.Lock()
	b.upsertLocked(AttentionItem{Session: "crew", Window: "other", Kind: AttentionQuestion})
	b.mu.Unlock()
	check(0)
	b.mu.Lock()
	_, err := b.snoozeLocked("2", SnoozeUntilChange)
	b.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	check(1)

	b.mu.Lock()
	_, ok := b.wakeLocked("2")
	b.mu.Unlock()
	if !ok {
		t.Fatal("could not wake the question")
	}
	check(0)
	b.renameSession("crew", "moved")
	if len(b.queueWarnings("crew", "a")) != 0 || len(b.queueWarnings("moved", "a")) != 1 {
		t.Fatal("pending warning lost on rename")
	}
	b.closeWindow("moved", "a")
	if b.needsQueueWarnings() {
		t.Fatal("warning survived pane closure")
	}
}

func TestQueueNoticeImportedLabel(t *testing.T) {
	const first = "488c6098-0000-0000-0000-000000000001"
	const second = "e10a5f09-0000-0000-0000-000000000002"
	live := func(s, w string) bool { return s == "crew" && (w == first || w == second) }
	data := []byte(`{"version":1,"next_id":3,"rev":3,"items":[
 {"id":"1","kind":"notice","seq":1,"session":"crew","name":"legacy","window":"` + first + `","summary":"` + uncertainPrompt + `"},
 {"id":"2","kind":"notice","seq":2,"session":"crew","name":"legacy","window":"` + second + `","summary":"` + uncertainPrompt + `","snoozed_until":-1},
 {"id":"3","kind":"notice","seq":3,"session":"crew","name":"legacy","window":"` + first + `","summary":"Temporary notice."}]}`)
	for generation := 1; generation <= 2; generation++ {
		a, _ := recordingAttention()
		a.loadKeeping("", live, live, data)
		items, _, _, pending := a.listWithWarnings(attentionQuery{snoozed: true})
		if len(items) != 2 || len(pending) != 0 {
			t.Fatalf("inbox=%d pending=%d", len(items), len(pending))
		}
		for i, it := range items {
			t.Logf("import %d #%s %s/%s window=%s snooze=%d", generation, it.ID, it.Session, it.Name, it.Window, it.SnoozedUntil)
			if it.ID != []string{"1", "2"}[i] || it.Window != []string{first, second}[i] || it.Name != []string{"legacy [488c6098]", "legacy [e10a5f09]"}[i] || it.SnoozedUntil != []int64{0, SnoozeUntilChange}[i] || it.Summary != uncertainPrompt {
				t.Error("wrong imported notice")
			}
		}
		a.mu.Lock()
		data = a.encodeLocked()
		a.mu.Unlock()
	}
}

func TestDeferredWarningFollowsSessionMove(t *testing.T) {
	a := adoptQueueNotice(t, attentionMaxItems).attention
	a.moveWindow("crew", "review", "a", 2)
	if warnings := a.queueWarnings("review", "a"); len(warnings) != 1 || warnings[0].Workspace != 2 {
		t.Errorf("Expected a warning in workspace 2 of review. Got %v", warnings)
	}
	a.closeSession("crew")
	if !a.needsQueueWarnings() {
		t.Fatal("Closing crew removed the warning for review")
	}
}
