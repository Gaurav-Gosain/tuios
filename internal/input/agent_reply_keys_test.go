package input

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type queueRecorder struct {
	calls   []map[string]any
	verbs   []string
	entries []map[string]any
}

func (q *queueRecorder) call(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
	q.verbs = append(q.verbs, verb)
	q.calls = append(q.calls, params)
	switch verb {
	case "queue-prompt":
		id := "q" + string(rune('1'+len(q.entries)))
		q.entries = append(q.entries, map[string]any{"id": id, "state": "waiting"})
		return json.Marshal(map[string]any{"id": id, "position": len(q.entries), "queued": len(q.entries)})
	case "list-queued":
		return json.Marshal(map[string]any{"entries": q.entries})
	case "cancel-queued":
		q.entries = q.entries[:len(q.entries)-1]
		return json.Marshal(map[string]any{"queued": len(q.entries)})
	}
	return json.Marshal(map[string]any{})
}

func (q *queueRecorder) count(verb string) int {
	n := 0
	for _, v := range q.verbs {
		if v == verb {
			n++
		}
	}
	return n
}

func (q *queueRecorder) lastText() string {
	for i, v := range slices.Backward(q.verbs) {
		if v == "queue-prompt" {
			s, _ := q.calls[i]["text"].(string)
			return s
		}
	}
	return ""
}

func pressRun(t *testing.T, o *app.OS, spec string) *app.OS {
	t.Helper()
	o, cmd := HandleKeyPress(keyEventFor(t, spec), o)
	if cmd != nil {
		if msg := cmd(); msg != nil {
			o.Update(msg)
		}
	}
	return o
}

func replyRowOS(t *testing.T) (*app.OS, *queueRecorder) {
	t.Helper()
	o := reachAgentsOS(t)
	o.Windows[0].AgentState = "working"
	o.Windows[0].AgentQueued = 0
	o.Mode = app.WindowManagementMode
	q := &queueRecorder{}
	o.SetInboxVerbCaller(q.call, func() string { return "nonce-1" })
	return o, q
}

// TestAgentRowUUndoesTheDrop: u on the rail's agent row, a moment after x
// dropped a message this client queued, queues its text again rather than
// marking the row unread. A u from send-keys does not, since the undo queues
// as the person.
func TestAgentRowUUndoesTheDrop(t *testing.T) {
	o, q := replyRowOS(t)
	o = pressRun(t, o, "r")
	if !o.InboxReplyOpen() {
		t.Fatal("r on the agent row did not open the reply line")
	}
	for _, k := range []string{"h", "i"} {
		o = pressRun(t, o, k)
	}
	o = pressRun(t, o, "enter")
	if q.count("queue-prompt") != 1 || q.lastText() != "hi" {
		t.Fatalf("the reply queued %v", q.calls)
	}
	o.Windows[0].AgentQueued = 1
	o = pressRun(t, o, "x")
	if q.count("cancel-queued") != 1 {
		t.Fatalf("x on the row sent %v", q.verbs)
	}

	o.ProcessingRemoteKeys = true
	o = pressRun(t, o, "u")
	o.ProcessingRemoteKeys = false
	if q.count("queue-prompt") != 1 {
		t.Fatal("a u from send-keys queued the dropped message as the person")
	}

	o = pressRun(t, o, "u")
	if q.count("queue-prompt") != 2 || q.lastText() != "hi" {
		t.Fatalf("u after the drop sent %v, want the text queued again", q.verbs)
	}
	if slices.Contains(o.RecentActions(), config.ActionAgentUnread) {
		return
	}
	t.Error("u was not dispatched as the agent row's action")
}

// TestAgentRowXFromSendKeysDropsNothing: x from send-keys on a row with a
// queue cancels nothing, since a drop cancels as the person.
func TestAgentRowXFromSendKeysDropsNothing(t *testing.T) {
	o, q := replyRowOS(t)
	o.Windows[0].AgentQueued = 1
	q.entries = []map[string]any{{"id": "q9", "state": "waiting"}}
	o.ProcessingRemoteKeys = true
	o = pressRun(t, o, "x")
	o.ProcessingRemoteKeys = false
	if q.count("cancel-queued") != 0 || q.count("list-queued") != 0 {
		t.Fatalf("x from send-keys sent %v", q.verbs)
	}
	rail := o.KeybindRegistry.Action(config.TableSidebar, "x")
	if got := o.RecentActions(); len(got) > 0 && got[len(got)-1] == rail {
		t.Error("x from send-keys fell through to the rail's own action")
	}
}

func TestSendNowPresets(t *testing.T) {
	for _, name := range config.Presets() {
		t.Run(name, func(t *testing.T) {
			cfg, err := config.ParseUserConfig([]byte("[keybindings]\npreset = \"" + name + "\"\n"))
			if err != nil {
				t.Fatal(err)
			}
			o, q := replyRowOS(t)
			o.KeybindRegistry = config.NewKeybindRegistry(cfg)
			if o.KeybindRegistry.Action(config.TableInbox, "Q") != config.ActionInboxQueue || o.KeybindRegistry.Action(config.TableInbox, "ctrl+s") != "" {
				t.Fatal("key conflict")
			}
			for _, key := range []string{"r", "h", "i", "ctrl+s"} {
				o = pressRun(t, o, key)
			}
			if o.InboxReplyOpen() || q.count("steer-agent") != 1 || q.count("queue-prompt") != 0 || q.count("send-text") != 0 {
				t.Fatal(q.verbs)
			}
		})
	}
}
