package session

import (
	"strconv"
	"sync"
	"testing"
)

// TestConditionsOnASession: with if_session_id, a verb reaches only the session
// that the caller read, also after its name went to another one.
func TestConditionsOnASession(t *testing.T) {
	d, sp := startTestDaemon(t)
	first, _, _ := twoWindowSession(t, d, "web")
	c := dialVerb(t, sp)
	result(t, callP(c, t, "rename-session", map[string]any{"session": "web", "name": "site", "if_session_id": first.ID}))
	second, err := d.manager.CreateSession("web", nil, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	for verb, params := range map[string]map[string]any{
		"kill-session":   {},
		"rename-session": {"name": "other"},
		"add-task":       {"title": "one"},
	} {
		params["session"], params["if_session_id"] = "web", first.ID
		mustRefuse(t, callP(c, t, verb, params), ErrVerbConditionFailed, verb+" of a name that went to another session")
	}
	if d.manager.GetSession("web") != second || d.manager.GetSession("site") != first || len(second.GetState().Tasks) != 0 {
		t.Fatal("a refused verb changed a session")
	}
	result(t, callP(c, t, "add-task", map[string]any{"session": "web", "title": "one", "if_session_id": second.ID}))
	result(t, callP(c, t, "kill-session", map[string]any{"session": "web", "if_session_id": second.ID}))
	if d.manager.GetSession("web") != nil || d.manager.GetSession("site") != first {
		t.Fatal("kill-session did not end the session that it names")
	}
}

// TestConditionHoldsWhileTheNameMoves: the name goes to another session while
// kill-session runs. The other session always stays.
func TestConditionHoldsWhileTheNameMoves(t *testing.T) {
	d, _ := startTestDaemon(t)
	for i := range 200 {
		name := "web-" + strconv.Itoa(i)
		first, err := d.manager.CreateSession(name, nil, 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() { _ = d.manager.deleteSessionIf(name, first.ID) })
		var second *Session
		wg.Go(func() {
			if _, err := d.manager.RenameSession(name, name+"-old"); err == nil {
				second, _ = d.manager.CreateSession(name, nil, 80, 24)
			}
		})
		wg.Wait()
		if second != nil && d.manager.GetSession(name) != second {
			t.Fatalf("round %d ended the session that took the name", i)
		}
	}
}

// TestConditionsOnACard: a verb that names the holder and the stage it read
// changes nothing when another pane took the card, or when the card moved.
func TestConditionsOnACard(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "work")
	c := dialVerb(t, sp)
	call := func(verb string, params map[string]any) map[string]any {
		params["session"], params["id"] = "work", "t1"
		return callP(c, t, verb, params)
	}
	result(t, callP(c, t, "add-task", map[string]any{"session": "work", "title": "one"}))
	result(t, call("claim-task", map[string]any{"window": a}))
	result(t, call("release-task", map[string]any{"if_holder": a}))
	result(t, call("claim-task", map[string]any{"window": b}))
	old := sess.GetState().Tasks[0]
	verbs := map[string]map[string]any{
		"release-task":   {},
		"finish-task":    {},
		"set-task-stage": {"stage": TaskStageTodo},
		"block-task":     {"reason": "waits"},
		"remove-task":    {},
	}
	conditions := []map[string]any{{"if_holder": a}, {"if_holder": ""}, {"if_stage_at": old.StageAt - 1}, {"if_session_id": "another"}}
	for verb, more := range verbs {
		for _, params := range conditions {
			for k, v := range more {
				params[k] = v
			}
			mustRefuse(t, call(verb, params), ErrVerbConditionFailed, verb)
			for k := range more {
				delete(params, k)
			}
		}
	}
	if now := sess.GetState().Tasks[0]; now.Holder != b || now.StageAt != old.StageAt || now.Blocked != nil || len(now.History) != len(old.History) {
		t.Fatalf("a refused verb changed the card from %+v to %+v", old, now)
	}
	held := map[string]any{"if_holder": b, "if_stage_at": old.StageAt, "if_session_id": sess.ID}
	result(t, call("release-task", held))
	result(t, call("set-task-stage", map[string]any{"stage": TaskStageTodo, "if_holder": "", "if_stage_at": old.StageAt}))
	mustRefuse(t, call("release-task", map[string]any{"if_holder": b, "host": "other"}), ErrVerbInvalidParams, "release-task with host and a condition")
	result(t, call("remove-task", map[string]any{"if_holder": ""}))
}

// TestCancelQueuedWhileTheAgentAsks: with if_no_question, an entry stays in the
// queue when the agent asks a question.
func TestCancelQueuedWhileTheAgentAsks(t *testing.T) {
	_, _, _, c, _, b := queueFixture(t)
	setAgentState(t, c, "work", b, "working", "", "")
	id := result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "next"}))["id"]
	setAgentState(t, c, "work", b, "needs_input", "", "")
	mustRefuse(t, callP(c, t, "cancel-queued", map[string]any{"session": "work", "window": b, "id": id, "if_no_question": true}), ErrVerbConditionFailed, "cancel-queued during a question")
	if got := queuedEntries(t, c, b); len(got) != 1 {
		t.Fatalf("list-queued = %v, want the entry", got)
	}
	mustRefuse(t, callP(c, t, "cancel-queued", map[string]any{"session": "work", "id": id, "if_no_question": true}), ErrVerbInvalidParams, "if_no_question without a window")
	setAgentState(t, c, "work", b, "working", "", "")
	result(t, callP(c, t, "cancel-queued", map[string]any{"session": "work", "window": b, "id": id, "if_no_question": true}))
	if got := queuedEntries(t, c, b); len(got) != 0 {
		t.Fatalf("list-queued = %v, want nothing", got)
	}
}
