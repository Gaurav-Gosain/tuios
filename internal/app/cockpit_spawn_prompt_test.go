package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func cmdMsgs(cmd tea.Cmd) (msgs []tea.Msg) {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			msgs = append(msgs, cmdMsgs(c)...)
		}
		return msgs
	}
	return append(msgs, msg)
}

// TestAnAgentGetsTheCardsPrompt: Start pressed before the client has read the
// card's prompt waits for it. The agent never gets the title in its place. A
// prompt that cannot be read starts nothing, and a text that the person wrote
// stays.
func TestAnAgentGetsTheCardsPrompt(t *testing.T) {
	const title, prompt = "Far session card", "Make the far retry back off."
	for _, tt := range []struct {
		name, preview, write string
		err                  error
		want, box, notice    string
	}{
		{name: "the prompt comes late", preview: prompt, want: prompt},
		{name: "the card has no prompt", want: title},
		{name: "the prompt cannot be read", preview: prompt, err: errors.New("no daemon"), box: title,
			notice: "tuios cannot read the prompt of t1. The task here is only its title."},
		{name: "the person writes a task", preview: prompt, write: "Something else", box: "Something else"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := sectionsTestOS(t, 160, 45)
			m.DaemonClient, m.AttachedHost = nil, ""
			started := ""
			m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
				switch verb {
				case "get-task":
					raw, _ := json.Marshal(map[string]string{"prompt": prompt})
					return raw, tt.err
				case "start-agent":
					started, _ = p["prompt"].(string)
				}
				return json.RawMessage("{}"), nil
			}, func() string { return "nonce" })
			cmd := m.CockpitNewAgentFor(session.TaskRow{ID: "t1", Session: "main", Title: title, Preview: tt.preview, Stage: session.TaskStageTodo})
			s := m.Inbox.ck.spawn
			s.read, s.worktree, s.agents, s.agent = true, false, []spawnAgent{{id: "claude-code", cmd: "claude", installed: true}}, 0
			s.machines, s.machine = []spawnMachine{{name: "here", up: true}}, 0
			runCmds(m.spawnStart())
			if tt.preview != "" && started != "" {
				t.Fatalf("the agent started with %q before the prompt was read", started)
			}
			if tt.write != "" {
				s.task.SetText(tt.write)
			}
			for _, msg := range cmdMsgs(cmd) {
				if msg, ok := msg.(spawnPromptMsg); ok {
					_, next := m.Update(msg)
					runCmds(next)
				}
			}
			if started != tt.want {
				t.Errorf("the agent started with %q, want %q", started, tt.want)
			}
			if tt.box != "" && (s.task.Text() != tt.box || s.notice != tt.notice) {
				t.Errorf("the sheet has the task %q and says %q, want %q and %q", s.task.Text(), s.notice, tt.box, tt.notice)
			}
		})
	}
}
