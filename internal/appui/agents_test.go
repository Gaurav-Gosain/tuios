package appui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type fakeDaemon struct {
	calls []string
	reply map[string]string
	fail  func(verb string, p map[string]any) error
}

func (f *fakeDaemon) call(verb string, p map[string]any, out any) error {
	var keys []string
	for k := range p {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	line := verb
	for _, k := range keys {
		line += fmt.Sprintf(" %s=%v", k, p[k])
	}
	f.calls = append(f.calls, line)
	if f.fail != nil {
		if err := f.fail(verb, p); err != nil {
			return err
		}
	}
	if out == nil || f.reply[verb] == "" {
		return nil
	}
	return json.Unmarshal([]byte(f.reply[verb]), out)
}

func choices() StartChoices {
	return StartChoices{
		Agents: []AgentProgram{
			{Harness: "codex", Name: "Codex", Command: "codex", UsageLimit: true},
			{Harness: "gemini", Name: "Gemini CLI", Command: "gemini", SignedIn: "no"},
			{Harness: "claude-code", Name: "Claude Code", Command: "claude", SignedIn: "yes"},
		},
		Folders: []string{"/src/web", "/src/api"},
	}
}

// TestDefaultsNeedOnlyText: text alone makes a start that can go, with an
// agent that can work and the folder used last.
func TestDefaultsNeedOnlyText(t *testing.T) {
	c := choices()
	n := c.Defaults(NewAgent{Text: "Add a dark mode"}, NewAgent{Harness: "codex"})
	if n.Harness != "claude-code" || n.Folder != "/src/web" || c.Problem("devbox", n) != "" || c.Warning(n) != "" {
		t.Fatalf("got %+v, problem %q", n, c.Problem("devbox", n))
	}
	card := Card{Task: dc.Task{ID: "t3", Session: "api", Title: "Fix the race"}}
	if n = c.Defaults(NewAgent{Card: &card}, NewAgent{Folder: "/src/api"}); n.Text != "Fix the race" || n.Folder != "/src/api" {
		t.Fatalf("the card gave %+v", n)
	}
	for want, n := range map[string]NewAgent{
		"Gemini CLI is not signed in on devbox. Sign in there, or choose another agent.": {Harness: "gemini", Folder: "/src"},
		"Choose a folder.": {Harness: "claude-code"},
		"This task has no project, so its agent cannot work in a new worktree.": {Harness: "claude-code", Folder: "/src", Worktree: true, Card: &card},
	} {
		if got := c.Problem("devbox", n); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// TestStartChoicesOrder: the program used most is first, a program that is
// not installed is left out, and folders come newest first.
func TestStartChoicesOrder(t *testing.T) {
	reply := map[string]string{
		"agent-readiness":    `{"agents":[{"harness":"aider","command":"aider"},{"harness":"codex","command":"codex","installed":true},{"harness":"agy","command":"agy","installed":true},{"harness":"gemini","command":"gemini","installed":true,"signed_in":"yes"},{"harness":"claude-code","command":"claude","installed":true,"signed_in":"yes"}]}`,
		"list-conversations": `{"conversations":[{"harness":"claude-code","cwd":"/old","ended_at":1},{"harness":"claude-code","cwd":"/new/","ended_at":9}]}`,
		"pane-usage":         `{"quota":[{"harness":"claude-code","model":"a","week":{"used_percent":10,"window_minutes":10080}},{"harness":"claude-code","model":"b","week":{"used_percent":20,"window_minutes":10080},"short":{"used_percent":62,"window_minutes":300}}]}`,
	}
	st := State{Agents: []dc.Agent{{Harness: "codex", Cwd: "/mid", StateAt: 5}}, Sessions: []dc.SessionRow{{Name: "a", Dir: "/home"}, {Name: "b", Dir: "/old"}}}
	call := func(verb string, p map[string]any, out any) error { return json.Unmarshal([]byte(reply[verb]), out) }
	c, err := ReadStartChoices(call, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Agents) != 4 || c.Agents[0].Harness != "claude-code" || c.Agents[2].Harness != "gemini" || c.Agents[0].Note() != "38% left in 5 h" {
		t.Fatalf("got %+v, note %q", c.Agents, c.Agents[0].Note())
	}
	if want := []string{"/new", "/mid", "/old", "/home"}; !slices.Equal(c.Folders, want) {
		t.Fatalf("got the folders %q, want %q", c.Folders, want)
	}
}

// TestStartCalls: the calls for a start in a folder, for a task and in a new
// worktree whose first branch name is taken.
func TestStartCalls(t *testing.T) {
	st := State{Sessions: []dc.SessionRow{{Name: "web", Dir: "/src/web"}, {Name: "api"}}, Agents: []dc.Agent{{Name: "add-a-dark-mode"}}}
	c := choices()
	for name, tc := range map[string]struct {
		n    NewAgent
		want []string
	}{
		"folder with a session": {NewAgent{Text: "Add a dark mode", Harness: "claude-code", Folder: "/src/web"}, []string{"start-agent agent=claude cwd=/src/web focus=false name=add-a-dark-mode-2 no_wait=true session=web"}},
		"new session":           {NewAgent{Harness: "claude-code", Folder: "/other/api"}, []string{"start-agent agent=claude cwd=/other/api focus=false no_wait=true session=api-2"}},
		"task": {NewAgent{Text: "Fix it", Harness: "claude-code", Folder: "/src/web", Card: &Card{Task: dc.Task{ID: "t3", Session: "api"}}},
			[]string{"start-agent agent=claude cwd=/src/web focus=false name=fix-it no_wait=true session=api task=t3 task_session=api"}},
		"worktree": {NewAgent{Text: "Fix it", Harness: "claude-code", Folder: "/src/web", Worktree: true, Card: &Card{Task: dc.Task{ID: "t3", Session: "api", Project: "p"}}},
			[]string{"new-worktree branch=fix-it command=[claude] new_branch=true repo=/src/web", "new-worktree branch=fix-it-2 command=[claude] new_branch=true repo=/src/web", "set-window name=fix-it session=web-fix-it-2 window=w9", "claim-task id=t3 session=api window=w9"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeDaemon{
				reply: map[string]string{"start-agent": `{"window_id":"w9"}`, "new-worktree": `{"window_id":"w9","session":"web-fix-it-2","branch":"fix-it-2"}`},
				fail: func(verb string, p map[string]any) error {
					if p["branch"] == "fix-it" {
						return &dc.VerbCallError{Code: "branch_exists"}
					}
					return nil
				},
			}
			got, err := c.Start(f.call, st, tc.n)
			if err != nil || got.Window != "w9" || !slices.Equal(f.calls, tc.want) {
				t.Fatalf("got %+v, %v, calls:\n%s", got, err, strings.Join(f.calls, "\n"))
			}
		})
	}
}

// TestStartFromABlockedCard: the daemon refuses an agent for a blocked card, so
// the start clears the block, and a start that fails puts it back.
func TestStartFromABlockedCard(t *testing.T) {
	card := &Card{Task: dc.Task{ID: "t3", Session: "web", Blocked: &dc.TaskBlock{Reason: "wait"}}}
	clear, start, back := "block-task clear=true id=t3 session=web", "start-agent agent=claude cwd=/src/web focus=false name=fix-it no_wait=true session=web task=t3 task_session=web", "block-task id=t3 reason=wait session=web"
	for name, tc := range map[string]struct {
		fail error
		want []string
	}{
		"starts": {want: []string{clear, start}},
		"fails":  {fail: &dc.VerbCallError{Code: "invalid_params"}, want: []string{clear, start, back}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeDaemon{fail: func(verb string, _ map[string]any) error {
				if verb == "start-agent" {
					return tc.fail
				}
				return nil
			}}
			_, err := choices().Start(f.call, State{}, NewAgent{Text: "Fix it", Harness: "claude-code", Folder: "/src/web", Card: card})
			if (err != nil) != (tc.fail != nil) || !slices.Equal(f.calls, tc.want) {
				t.Fatalf("%v, calls:\n%s", err, strings.Join(f.calls, "\n"))
			}
		})
	}
}

// TestUndoStart: taking a start back stops the agent and puts the card back,
// and it removes a new worktree only when the daemon says nothing changed.
func TestUndoStart(t *testing.T) {
	tree := StartedAgent{Session: "web-fix", Window: "w9", Branch: "fix"}
	card := &Card{Task: dc.Task{ID: "t3", Session: "api", Stage: dc.StageTodo}}
	look, remove, stop := "list-worktrees changes=true session=web-fix", "remove-worktree session=web-fix", "close-window session=web-fix window=w9"
	panes := "list-windows session=web-fix"
	release, reset := "release-task id=t3 if_holder=w9 if_stage_at=5 session=api", "set-task-stage id=t3 if_holder= if_stage_at=5 session=api stage=todo"
	for name, tc := range map[string]struct {
		s     StartedAgent
		card  *Card
		trees string
		panes string
		dirty bool
		held  string
		taken string
		want  []string
		kept  bool
	}{
		"old session":                  {s: StartedAgent{Session: "web", Window: "w9"}, want: []string{"close-window session=web window=w9"}},
		"card another pane took":       {s: StartedAgent{Session: "web", Window: "w9"}, card: card, held: `{"stage":"doing","holder":{"window":"w7"}}`, want: []string{"get-task id=t3 session=api", "close-window session=web window=w9"}, kept: true},
		"card nobody holds":            {s: StartedAgent{Session: "web", Window: "w9"}, card: card, held: `{"stage":"doing"}`, want: []string{"get-task id=t3 session=api", "close-window session=web window=w9"}, kept: true},
		"card of an agent that quit":   {s: StartedAgent{Session: "web", Window: "w9"}, card: card, held: `{"stage":"doing","stage_at":5,"history":[{"action":"released","by":"tuios","holder":"w9","reason":"agent left"}]}`, want: []string{"get-task id=t3 session=api", reset, "close-window session=web window=w9"}},
		"card another agent quit":      {s: StartedAgent{Session: "web", Window: "w9"}, card: card, held: `{"stage":"doing","stage_at":5,"history":[{"action":"released","by":"tuios","holder":"w7","reason":"agent left"}]}`, want: []string{"get-task id=t3 session=api", "close-window session=web window=w9"}, kept: true},
		"card that a person gave back": {s: StartedAgent{Session: "web", Window: "w9"}, card: card, held: `{"stage":"doing","stage_at":5,"history":[{"action":"released","by":"shell","holder":"w9"}]}`, want: []string{"get-task id=t3 session=api", "close-window session=web window=w9"}, kept: true},
		"card that moved on":           {s: StartedAgent{Session: "web", Window: "w9"}, card: card, held: `{"stage":"review","holder":{"window":"w9"}}`, want: []string{"get-task id=t3 session=api", "close-window session=web window=w9"}, kept: true},
		"card":                         {s: StartedAgent{Session: "web", Window: "w9"}, card: card, held: `{"stage":"doing","stage_at":5,"holder":{"window":"w9"}}`, want: []string{"get-task id=t3 session=api", release, reset, "close-window session=web window=w9"}},
		"card taken just now":          {s: StartedAgent{Session: "web", Window: "w9"}, card: card, held: `{"stage":"doing","stage_at":5,"holder":{"window":"w9"}}`, taken: "release-task", want: []string{"get-task id=t3 session=api", release, "close-window session=web window=w9"}, kept: true},
		"card taken after":             {s: StartedAgent{Session: "web", Window: "w9"}, card: card, held: `{"stage":"doing","stage_at":5,"holder":{"window":"w9"}}`, taken: "set-task-stage", want: []string{"get-task id=t3 session=api", release, reset, "close-window session=web window=w9"}, kept: true},
		"clean copy":                   {s: tree, trees: `{"changes":0,"commits":0}`, panes: `{"window_id":"w9"}`, want: []string{look, stop, panes, remove}},
		"copy with a pane":             {s: tree, trees: `{"changes":0,"commits":0}`, panes: `{"window_id":"w9"},{"window_id":"w10"}`, want: []string{look, stop, panes}, kept: true},
		"changed copy":                 {s: tree, trees: `{"changes":2,"commits":0}`, want: []string{look, stop}, kept: true},
		"copy with commit":             {s: tree, trees: `{"changes":0,"commits":1}`, want: []string{look, stop}, kept: true},
		"unknown copy":                 {s: tree, trees: `{"changes":-1}`, want: []string{look, stop}, kept: true},
		"changed just now":             {s: tree, trees: `{"changes":0,"commits":0}`, dirty: true, want: []string{look, stop, panes, remove}, kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeDaemon{
				reply: map[string]string{"get-task": tc.held, "release-task": `{"stage":"doing","stage_at":5}`, "list-windows": `{"windows":[` + tc.panes + `]}`, "list-worktrees": `{"worktrees":[` + tc.trees + `]}`},
				fail: func(verb string, _ map[string]any) error {
					if tc.dirty && verb == "remove-worktree" {
						return &dc.VerbCallError{Code: "worktree_dirty"}
					}
					if tc.taken == verb {
						return &dc.VerbCallError{Code: dc.ErrVerbConditionFailed}
					}
					return nil
				},
			}
			kept, err := tc.s.Undo(f.call, tc.card)
			if err != nil || (kept != "") != tc.kept || !slices.Equal(f.calls, tc.want) {
				t.Fatalf("kept %q, %v, calls:\n%s", kept, err, strings.Join(f.calls, "\n"))
			}
		})
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{
		"Add a dark mode switch to the settings":   "add-a-dark-mode",
		"  fix: the RACE in upload/queue.go\nmore": "fix-the-race-in",
		"修正": "",
	} {
		if got := AgentName(in, State{}); got != want {
			t.Errorf("%q gave %q, want %q", in, got, want)
		}
	}
	if got := BranchName("修正"); got != "agent" {
		t.Errorf("got %q", got)
	}
}

func card(stage string, holder *dc.TaskHolder, block *dc.TaskBlock) Card {
	return Card{Machine: "devbox", Task: dc.Task{ID: "t1", Session: "web", Stage: stage, Holder: holder, Blocked: block}}
}

// TestBoardColumns: where a card is, and what it says there.
func TestBoardColumns(t *testing.T) {
	works, asks := &dc.TaskHolder{Window: "w1", Name: "reader", State: dc.AgentWorking}, &dc.TaskHolder{Window: "w1", Name: "reader", State: dc.AgentNeedsInput}
	for _, tc := range []struct {
		c    Card
		col  Column
		says string
	}{
		{card("todo", nil, nil), ColToDo, ""},
		{card("doing", works, nil), ColWorking, "reader"},
		{card("doing", nil, nil), ColWorking, "No agent works on it"},
		{card("doing", asks, nil), ColNeedsYou, "reader asks you"},
		{card("verify", works, &dc.TaskBlock{Reason: "The key is missing"}), ColNeedsYou, "The key is missing"},
		{card("review", works, nil), ColReview, "reader"},
		{card("shipped", asks, nil), ColDone, ""},
	} {
		if tc.c.Column() != tc.col || tc.c.Status() != tc.says {
			t.Errorf("%s gave %v %q, want %v %q", tc.c.Stage, tc.c.Column(), tc.c.Status(), tc.col, tc.says)
		}
	}
	b := BoardOf([]Card{card("doing", asks, nil), card("todo", nil, nil)})
	if b.First() != ColNeedsYou || len(b[ColToDo]) != 1 {
		t.Errorf("got %+v", b)
	}
}

// TestBoardMoves: the calls that a drop makes and the calls that take it back.
func TestBoardMoves(t *testing.T) {
	works, block := &dc.TaskHolder{Window: "w1", State: dc.AgentWorking}, &dc.TaskBlock{Reason: "wait"}
	run := func(steps []VerbCall) []string {
		f := &fakeDaemon{}
		_ = Run(f.call, steps)
		return f.calls
	}
	for name, tc := range map[string]struct {
		c        Card
		to       Column
		start    bool
		why      bool
		do, undo []string
	}{
		"same column":       {c: card("todo", nil, nil), to: ColToDo},
		"needs an agent":    {c: card("todo", nil, nil), to: ColWorking, start: true},
		"by itself":         {c: card("doing", works, nil), to: ColNeedsYou, why: true},
		"agent asks":        {c: card("doing", &dc.TaskHolder{Window: "w1", State: dc.AgentNeedsInput}, nil), to: ColWorking, why: true},
		"blocked, and asks": {c: card("doing", &dc.TaskHolder{Window: "w1", State: dc.AgentNeedsInput}, block), to: ColWorking, why: true},
		"to review":         {c: card("doing", works, nil), to: ColReview, do: []string{"set-task-stage id=t1 session=web stage=review"}, undo: []string{"set-task-stage id=t1 session=web stage=doing"}},
		"done":              {c: card("review", works, nil), to: ColDone, do: []string{"finish-task id=t1 session=web"}, undo: []string{"set-task-stage id=t1 session=web stage=review", "claim-task id=t1 session=web window=w1"}},
		"back to to do":     {c: card("doing", works, block), to: ColToDo, do: []string{"block-task clear=true id=t1 session=web", "release-task id=t1 session=web", "set-task-stage id=t1 session=web stage=todo"}, undo: []string{"set-task-stage id=t1 session=web stage=doing", "claim-task id=t1 session=web window=w1", "block-task id=t1 reason=wait session=web"}},
		"unblock to work":   {c: card("doing", works, block), to: ColWorking, do: []string{"block-task clear=true id=t1 session=web"}, undo: []string{"set-task-stage id=t1 session=web stage=doing", "block-task id=t1 reason=wait session=web"}},
	} {
		m := tc.c.MoveTo(tc.to)
		if m.Start != tc.start || (m.Why != "") != tc.why || !slices.Equal(run(m.Do), tc.do) || !slices.Equal(run(m.Undo), tc.undo) {
			t.Errorf("%s gave %+v", name, m)
		}
	}
}

func TestApplyTaskEvents(t *testing.T) {
	cards := Apply(nil, "devbox", dc.Task{ID: "t1", Session: "web", Stage: "todo"}, false)
	cards = Apply(cards, "devbox", dc.Task{ID: "t1", Session: "web", Stage: "doing"}, false)
	cards = Apply(cards, "laptop", dc.Task{ID: "t1", Session: "web", Stage: "todo"}, false)
	if len(cards) != 2 || cards[0].Stage != "doing" {
		t.Fatalf("got %+v", cards)
	}
	if cards = Apply(cards, "devbox", dc.Task{ID: "t1", Session: "web"}, true); len(cards) != 1 || cards[0].Machine != "laptop" {
		t.Fatalf("got %+v", cards)
	}
}

// TestTeams: a chain of agents over two machines is one team, and an agent
// whose lead is gone is in none.
func TestTeams(t *testing.T) {
	st := map[string]State{
		"devbox": {Agents: []dc.Agent{{Window: "lead"}, {Window: "a", Parent: &dc.AgentParent{PaneRef: dc.PaneRef{Window: "lead"}}, State: dc.AgentWorking},
			{Window: "b", Parent: &dc.AgentParent{PaneRef: dc.PaneRef{Window: "a"}}}, {Window: "orphan", Parent: &dc.AgentParent{PaneRef: dc.PaneRef{Window: "x"}, Gone: true}}, {Window: "alone"}}},
		"laptop": {Agents: []dc.Agent{{Window: "far", LinkLead: &dc.LinkLead{Machine: "DevBox", Window: "lead"}}}},
	}
	teams := TeamsOf([]string{"devbox", "laptop"}, func(m string) State { return st[m] })
	if len(teams) != 1 || teams[0].Lead.Agent.Window != "lead" {
		t.Fatalf("got %+v", teams)
	}
	got := map[string]int{}
	for _, m := range teams[0].Members {
		got[m.Machine+" "+m.Agent.Window] = m.Depth
	}
	if want := map[string]int{"devbox a": 1, "devbox b": 2, "laptop far": 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if n := teams[0].Counts(); n[GroupWorking] != 1 || n[GroupQuiet] != 2 {
		t.Fatalf("got the counts %v", n)
	}
}
