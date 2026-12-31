package session

import "testing"

func TestMoveDetachedResizesPane(t *testing.T) {
	d, _ := startTestDaemon(t)
	src, id, _ := twoWindowSession(t, d, "from")
	dst, err := d.manager.CreateSession("dest", &SessionConfig{}, 140, 45)
	if err != nil {
		t.Fatal(err)
	}
	if err = dst.mutateState(func(st *SessionState) error { st.AutoTiling = true; return nil }); err != nil {
		t.Fatal(err)
	}
	w := src.GetState().Windows[0]
	pty := src.GetPTY(w.PTYID)
	if err = pty.Resize(43, 8); err != nil {
		t.Fatal(err)
	}
	if _, err = d.moveWindowToSession(src, dst, id, 1, false); err != nil {
		t.Fatal(err)
	}
	box := dst.layoutBox()
	if cols, rows := pty.Size(); cols != box.W-2 || rows != box.H-2 {
		t.Fatalf("pane %dx%d in %+v", cols, rows, box)
	}
}

func TestHumanMailStaysWithThreadAfterSenderMoves(t *testing.T) {
	d, sp := startTestDaemon(t)
	src, pane, _ := twoWindowSession(t, d, "work")
	dst := makeSessionWithWindow(t, d, "review")
	c := dialVerb(t, sp)
	msg := result(t, sendJSON(t, c, 1, map[string]any{"session": "work", "to": AgentInboxHuman, "from": pane, "text": "Ready to review"}))
	items := waitAttention(t, c, "mail", hasKind(AttentionMail, pane))
	id := items[0]["id"].(string)
	if _, err := d.moveWindowToSession(src, dst, pane, 1, false); err != nil {
		t.Fatal(err)
	}
	if it, ok := d.attentionItemAnywhere(id); !ok || it.Session != "work" {
		t.Errorf("The message must stay in work. Got %v", it)
	}
	res := result(t, callVerb(t, c, "read-agent-messages", map[string]any{"session": "work", "to": AgentInboxHuman, "thread": msg["thread_id"]}))
	if res["marked_read"] != float64(1) {
		t.Fatalf("Expected one message in work. Got %v", res)
	}
	if _, ok := d.attentionItemAnywhere(id); ok {
		t.Fatal("The Inbox still lists the message after the read")
	}
}

func TestUndoDismissAfterSessionMove(t *testing.T) {
	d, sp := startTestDaemon(t)
	src, pane, _ := twoWindowSession(t, d, "work")
	dst := makeSessionWithWindow(t, d, "review")
	c := dialVerb(t, sp)
	setAgentState(t, c, "work", pane, "needs_input", "question", "Which target?")
	items := waitAttention(t, c, "a question", hasKind(AttentionQuestion, pane))
	id := items[0]["id"].(string)
	if _, ok := d.attention.dismiss(id); !ok {
		t.Fatal("Could not dismiss the question")
	}
	if _, err := d.moveWindowToSession(src, dst, pane, 2, false); err != nil {
		t.Fatal(err)
	}
	if _, err := d.markAttentionRestore(markAttentionParams{ID: id}); err != nil {
		t.Fatal(err)
	}
	if it, ok := d.attentionItemAnywhere(id); !ok || it.Session != "review" || it.Workspace != 2 {
		t.Fatalf("Expected the question in workspace 2 of review. Got %v", it)
	}
}

func TestFinishedTurnFollowsSessionMove(t *testing.T) {
	for _, sleeping := range []bool{false, true} {
		a, events, _ := lifecycleStore(t)
		a.noteSessionEvent("work", agentEvent("win", "working", "idle", "", "done", 0, 1))
		before := openItems(t, a)[0]
		if sleeping {
			if err := snooze(t, a, before.ID, SnoozeUntilChange); err != nil {
				t.Fatal(err)
			}
		}
		n := len(*events)
		a.noteSessionEvent("review", SessionEvent{Type: EventWindowMoved, Window: "win", Workspace: 3})
		a.moveWindow("work", "review", "win", 3)
		want := AttentionUpdated
		if sleeping {
			if _, err := a.restore(before.ID); err != nil {
				t.Fatal(err)
			}
			want = AttentionOpened
		}
		if len(*events) != n+1 || (*events)[n].Action != want {
			t.Fatalf("Expected one %s event. Got %v", want, (*events)[n:])
		}
		it := (*events)[n].Attention
		if it.ID != before.ID || it.Seq <= before.Seq || it.Session != "review" || it.Workspace != 3 {
			t.Fatalf("Expected the same turn in workspace 3 of review. Got %v", it)
		}
	}
}
