//go:build mygo0

package phone

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (r *safeRig) row(t *testing.T, it dc.AttentionItem, ag func(*dc.Agent)) {
	t.Helper()
	r.b.set(func(m *Machine) {
		m.State.Items = nil
		if it.ID != "" {
			m.State.Items = []dc.AttentionItem{it}
		}
		m.State.Agents[0].State = dc.AgentIdle
		if ag != nil {
			ag(&m.State.Agents[0])
		}
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	})
	r.a.SetTab(TabInbox)
	frames(r.tt)
}

// TestInboxTouchShowsTheThing touches a row of each kind that an Inbox can
// hold. Each touch must show the thing itself with what the person can do,
// and never a bare terminal.
func TestInboxTouchShowsTheThing(t *testing.T) {
	item := func(kind, summary string) dc.AttentionItem {
		return dc.AttentionItem{ID: "i1", Kind: kind, Session: "web", Window: "w1", Harness: "claude-code", Name: "reader", Summary: summary, Since: 1}
	}
	with := func(it dc.AttentionItem, fn func(*dc.AttentionItem)) dc.AttentionItem {
		fn(&it)
		return it
	}
	failed := func(ag *dc.Agent) {
		ag.State, ag.Reason, ag.Meta = dc.AgentErrored, "the API refused the key", map[string]any{"prompt": "Add a dark mode switch"}
	}
	noPlace := func(it *dc.AttentionItem) { it.Session, it.Window, it.Harness = "", "", "" }
	for name, tc := range map[string]struct {
		item  dc.AttentionItem
		agent func(*dc.Agent)
		row   string
		want  []string
		not   []string
		talk  bool
	}{
		"mail": {item: with(item(dc.AttentionMail, "The build is green"), func(it *dc.AttentionItem) { it.Thread = 7 }), row: "The build is green",
			want: []string{"Mail from reader", "All 214 tests pass on both machines.", "Open the conversation", "Open the pane"}, not: []string{"An older message"}},
		"failed":          {agent: failed, row: "the API refused the key", want: []string{"reader stopped with an error", "It worked on: Add a dark mode switch", "Open the conversation", "Open the pane"}},
		"failed item":     {item: item(dc.AttentionErrored, "the API refused the key"), agent: failed, row: "the API refused the key", want: []string{"reader stopped with an error", "Dismiss"}},
		"notice":          {item: with(item(dc.AttentionErrored, "tuios does not start new agents."), func(it *dc.AttentionItem) { noPlace(it); it.Name = "Low memory" }), row: "Low memory", want: []string{"tuios does not start new agents.", "Dismiss"}, not: []string{"stopped with an error", "Open the pane"}},
		"resume":          {item: with(item(dc.AttentionResume, "claude --resume 4f2a"), func(it *dc.AttentionItem) { it.RiskyFlags = []string{"--dangerously-skip-permissions"} }), row: "It stopped when tuios", want: []string{"Resume reader?", "Resume", "This command turns off safety checks:\n--dangerously-skip-permissions", "claude --resume 4f2a"}},
		"resume waits":    {item: with(item(dc.AttentionResume, "claude --resume 4f2a"), func(it *dc.AttentionItem) { it.WaitsFor = "memory" }), row: "It stopped when tuios", want: []string{"It starts when devbox has enough free memory."}, not: []string{"Resume reader?"}},
		"mail that waits": {item: with(item(dc.AttentionHeldMail, "2 messages for this machine wait on laptop"), func(it *dc.AttentionItem) { noPlace(it); it.Name, it.ForHost = "laptop", "laptop" }), row: "laptop", want: []string{"Mail waits on laptop", "Dismiss"}, not: []string{"Snooze"}},
		"access": {item: with(item(dc.AttentionAsk, "reader asks to answer its workers"), func(it *dc.AttentionItem) {
			it.RequestID, it.Options = "r1", []string{"Yes", "No"}
			it.Access = &dc.AccessAsk{Who: "claude in pane w1", Reason: "Three workers wait.", Meaning: []string{"It can answer their questions."}, Warning: "It can allow commands."}
		}), row: "reader asks to answer its workers", want: []string{"Asked by claude in pane w1.", "Three workers wait.", "It can answer their questions.", "It can allow commands.", "Answer this on devbox. tuios shows the question on its screen."}, not: []string{"Yes", "No", "Send"}},
		"upgrade": {item: with(item(dc.AttentionAsk, "Upgrade tuios to v0.15.0?"), func(it *dc.AttentionItem) {
			it.RequestID, it.Options, it.Upgrade = "r1", []string{"Yes", "No"}, &dc.UpgradeAsk{}
		}), row: "Upgrade tuios to v0.15.0?", want: []string{"Answer this on devbox. tuios shows the question on its screen."}, not: []string{"Yes", "No"}},
		"ask":      {item: with(item(dc.AttentionAsk, "Ship it now?"), func(it *dc.AttentionItem) { it.RequestID, it.Options = "r1", []string{"Ship", "Wait"} }), row: "Ship it now?", want: []string{"Ship", "Wait"}},
		"question": {item: item(dc.AttentionQuestion, "Which one?"), row: "Which one?", talk: true},
		"done": {agent: func(ag *dc.Agent) {
			ag.State, ag.FinishedUnread, ag.Meta = "done", true, map[string]any{"prompt": "Add a dark mode switch"}
		}, row: "Add a dark mode switch", talk: true},
		"working": {agent: func(ag *dc.Agent) { ag.State, ag.Message = dc.AgentWorking, "Editing split.go" }, row: "Editing split.go", talk: true},
	} {
		for size, wh := range map[string][2]int{"phone": {393, 852}, "tablet": {1280, 800}} {
			t.Run(name+" "+size, func(t *testing.T) {
				r := safeApp(t, wh[0], wh[1])
				r.b.changes = func(verb string, p map[string]any, out any) error {
					if verb != "read-agent-messages" || p["thread"] != uint64(7) || p["peek"] != true {
						return nil
					}
					return json.Unmarshal([]byte(`{"messages":[{"from":"w1","to":"human","text":"An older message"},{"from":"human","to":"w1","text":"Tell me when it is green"},{"from":"w1","to":"human","was_unread":true,"text":"The build is green\nAll 214 tests pass on both machines."}]}`), out)
				}
				r.row(t, tc.item, tc.agent)
				clickPart(t, r, tc.row)
				until(t, r.tt, "the touch does not show the thing", func() bool {
					if tc.talk {
						top := r.a.top()
						return r.a.sheet == nil && top != nil && top.Kind == routeTalk && top.Window == "w1"
					}
					for _, w := range tc.want {
						if !hasPart(r, w) {
							return false
						}
					}
					return r.a.sheet != nil && r.a.top() == nil
				})
				for _, w := range tc.not {
					if r.tt.HasText(w) {
						t.Errorf("the sheet shows %q: %q", w, r.tt.Texts())
					}
				}
			})
		}
	}
}

func (b *safeBackend) Do(machine, verb string, params map[string]any) (map[string]any, error) {
	out := map[string]any{}
	return out, b.Call(machine, verb, params, &out)
}

func hasPart(r *safeRig, part string) bool {
	return strings.Contains(strings.Join(r.tt.Texts(), "\n"), part)
}

func clickPart(t *testing.T, r *safeRig, part string) {
	t.Helper()
	for _, x := range r.tt.Texts() {
		if strings.Contains(x, part) {
			click(t, r.tt, x)
			frames(r.tt)
			return
		}
	}
	t.Fatalf("no row says %q: %q", part, r.tt.Texts())
}

// TestResumeFromTheInbox: Resume asks the daemon to resume that pane, and
// then shows its conversation.
func TestResumeFromTheInbox(t *testing.T) {
	r := safeApp(t, 393, 852)
	r.row(t, dc.AttentionItem{ID: "i1", Kind: dc.AttentionResume, Session: "web", Window: "w1", Harness: "claude-code", Name: "reader", Summary: "claude --resume 4f2a"}, nil)
	clickPart(t, r, "It stopped when tuios")
	var got []string
	r.b.changes = func(verb string, p map[string]any, _ any) error {
		if verb == "resume-agent" {
			got = append(got, verb+" "+p["session"].(string)+" "+p["window"].(string))
		}
		return nil
	}
	click(t, r.tt, "Resume")
	until(t, r.tt, "the conversation does not open", func() bool { top := r.a.top(); return top != nil && top.Kind == routeTalk })
	if len(got) != 1 || got[0] != "resume-agent web w1" {
		t.Fatalf("the app called %q", got)
	}
}
