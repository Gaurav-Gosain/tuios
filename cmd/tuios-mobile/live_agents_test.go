package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const standInBox = `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn": true}'; exit 0; fi
bar=$(printf '%40s' '' | sed 's/ /─/g')
box() { printf '%s\n❯ \n%s\n' "$bar" "$bar"; }
echo "stand-in agent in $(pwd)"
box
while read -r line; do echo "got $line"; box; done
`

func (l *live) call(verb string, p map[string]any, out any) error {
	return l.b.Call(l.machine, verb, p, out)
}

func (l *live) state() appui.State { return l.b.Snapshot().Machines[0].State }

func (l *live) repo() string {
	l.t.Helper()
	here, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		l.t.Skipf("the test does not run in a repository: %v", err)
	}
	dir := filepath.Join(l.base, "shop")
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", "--no-checkout", "file://"+strings.TrimSpace(string(here)), dir).CombinedOutput(); err != nil {
		l.t.Fatalf("git clone: %v\n%s", err, out)
	}
	return dir
}

func (l *live) shows(s appui.StartedAgent, text string) bool {
	var out struct {
		Content string `json:"content"`
	}
	return l.call("capture-pane", map[string]any{"session": s.Session, "window": s.Window, "unwrap": true}, &out) == nil && strings.Contains(out.Content, text)
}

// TestLiveNewAgent starts agents as the New sheet does, in a folder and in
// new worktrees, and gives each its first prompt through its queue.
func TestLiveNewAgent(t *testing.T) {
	l := startLive(t, 393, 852)
	repo := l.repo()
	if err := os.WriteFile(filepath.Join(l.base, "agents", "claude"), []byte(standInBox), 0o700); err != nil {
		t.Fatal(err)
	}
	c, err := appui.ReadStartChoices(l.call, l.state())
	if err != nil {
		t.Fatal(err)
	}
	n := c.Defaults(appui.NewAgent{Text: "Add a dark mode switch", Folder: repo}, appui.NewAgent{})
	if why := c.Problem(l.machine, n); why != "" || n.Harness != "claude-code" {
		t.Fatalf("the start cannot go: %q, %+v", why, n)
	}
	sessions := map[string]bool{}
	for try, tree := range []bool{false, true, true} {
		n.Worktree = tree
		s, err := c.Start(l.call, l.state(), n)
		if err != nil {
			t.Fatal(err)
		}
		if sessions[s.Session] || s.Window == "" || !strings.HasPrefix(s.Name, "add-a-dark-mode") {
			t.Fatalf("started %+v beside %v", s, sessions)
		}
		sessions[s.Session] = true
		folder := repo
		if tree {
			folder = s.Folder
		}
		l.until("the agent runs in "+folder, func() bool { return l.shows(s, "stand-in agent in "+folder) })
		l.until("the machine lists the agent", func() bool { return s.Listed(l.state()) })
		if _, err := l.b.Queue(l.machine, dc.QueuedPrompt{Session: s.Session, Window: s.Window, Text: n.Text, ID: "first-" + s.Window}); err != nil {
			t.Fatalf("the queue refuses the first prompt: %v", err)
		}
		if err := l.call("set-agent-state", map[string]any{"session": s.Session, "window": s.Window, "state": "idle", "harness": "claude-code"}, nil); err != nil {
			t.Fatal(err)
		}
		l.until("the agent gets the prompt", func() bool { return l.shows(s, n.Text) })
		changed := try == 2
		if changed {
			if err := os.WriteFile(filepath.Join(folder, "new.txt"), []byte("work"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		kept, err := s.Undo(l.call, nil)
		if err != nil || (kept != "") != changed {
			t.Fatalf("undo of start %d: %q, %v", try, kept, err)
		}
		if _, err := os.Stat(folder); (err == nil) != (!tree || changed) {
			t.Fatalf("undo of start %d left %s: %v", try, folder, err)
		}
		l.until("the agent is gone", func() bool { return !s.Listed(l.state()) })
	}
}

// TestLiveUndoKeepsOtherTerminals: another client opens a terminal beside a new
// agent. An undo of the start closes the agent and leaves the other terminal, in
// a new session and in a new worktree.
func TestLiveUndoKeepsOtherTerminals(t *testing.T) {
	l := startLive(t, 393, 852)
	repo := l.repo()
	c, err := appui.ReadStartChoices(l.call, l.state())
	if err != nil {
		t.Fatal(err)
	}
	for _, tree := range []bool{false, true} {
		n := c.Defaults(appui.NewAgent{Text: "Count the retries", Folder: repo, Worktree: tree}, appui.NewAgent{})
		s, err := c.Start(l.call, l.state(), n)
		if err != nil {
			t.Fatal(err)
		}
		var other struct {
			Window string `json:"window_id"`
		}
		if err := l.call("new-window", map[string]any{"session": s.Session, "focus": false}, &other); err != nil || other.Window == "" {
			t.Fatalf("no other terminal: %+v, %v", other, err)
		}
		kept, err := s.Undo(l.call, nil)
		if err != nil || (kept != "") != tree {
			t.Fatalf("undo with a worktree %v: %q, %v", tree, kept, err)
		}
		var left struct {
			Windows []struct {
				ID string `json:"window_id"`
			} `json:"windows"`
		}
		l.until("only the other terminal is left", func() bool {
			return l.call("list-windows", map[string]any{"session": s.Session}, &left) == nil && len(left.Windows) == 1 && left.Windows[0].ID == other.Window
		})
		if tree {
			if _, err := os.Stat(s.Folder); err != nil {
				t.Errorf("the copy went with the undo: %v", err)
			}
		}
	}
}

// TestLiveUndoCardStart takes back starts that came from a card. The card is
// then as it was, the agent is gone, and a copy stays only with changes in it.
func TestLiveUndoCardStart(t *testing.T) {
	l := startLive(t, 393, 852)
	repo := l.repo()
	if err := os.WriteFile(filepath.Join(l.base, "agents", "claude"), []byte(standInBox), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ project, block, tree, changed bool }{
		"in its session": {},
		"blocked":        {block: true},
		"clean copy":     {project: true, tree: true},
		"changed copy":   {project: true, tree: true, changed: true},
	} {
		t.Run(name, func(t *testing.T) {
			add := appui.AddCard(liveSession, "Card "+name)
			if tc.project {
				add.Params["project"] = "https://example.com/shop.git"
			}
			var made dc.Task
			if err := l.call(add.Verb, add.Params, &made); err != nil {
				t.Fatal(err)
			}
			if tc.block {
				if err := l.call("block-task", map[string]any{"session": liveSession, "id": made.ID, "reason": "The key is missing"}, nil); err != nil {
					t.Fatal(err)
				}
			}
			read := func() appui.Card {
				t.Helper()
				cards, err := appui.ReadCards(l.machine, l.call)
				if err != nil {
					t.Fatal(err)
				}
				for _, c := range cards {
					if c.ID == made.ID {
						return c
					}
				}
				t.Fatalf("card %s is not on the board", made.ID)
				return appui.Card{}
			}
			was := read()
			c, err := appui.ReadStartChoices(l.call, l.state())
			if err != nil {
				t.Fatal(err)
			}
			n := c.Defaults(appui.NewAgent{Card: &was, Folder: repo}, appui.NewAgent{})
			n.Worktree = tc.tree
			s, err := c.Start(l.call, l.state(), n)
			if err != nil || s.Note != "" {
				t.Fatalf("started %+v: %v", s, err)
			}
			if _, w, ok := read().Pane(); !ok || w != s.Window {
				t.Fatalf("the agent does not hold the card: %+v", read())
			}
			if tc.changed {
				if err := os.WriteFile(filepath.Join(s.Folder, "new.txt"), []byte("work"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			kept, err := s.Undo(l.call, &was)
			if err != nil || (kept != "") != tc.changed {
				t.Fatalf("undo: %q, %v", kept, err)
			}
			got := read()
			if got.Holder != nil || got.Stage != was.Stage || got.Column() != was.Column() || got.Status() != was.Status() {
				t.Fatalf("the card is %+v, want %+v", got, was)
			}
			if tc.tree {
				if _, err := os.Stat(s.Folder); (err == nil) != tc.changed {
					t.Fatalf("the copy after the undo: %v", err)
				}
			}
			var left struct {
				Agents []dc.Agent `json:"agents"`
			}
			if err := l.call("list-agents", map[string]any{"all_sessions": true, "all": true}, &left); err != nil {
				t.Fatal(err)
			}
			for _, ag := range left.Agents {
				if ag.Window == s.Window {
					t.Fatalf("the agent still runs: %+v", ag)
				}
			}
		})
	}
}

// TestLiveUndoAfterTheAgentQuit takes back a start whose agent ended by itself.
// The daemon took the card from it, and the card still goes back to its column.
func TestLiveUndoAfterTheAgentQuit(t *testing.T) {
	l := startLive(t, 393, 852)
	repo := l.repo()
	quits := strings.Replace(standIn, "exec cat", "sleep 3\nexec cat", 1)
	if err := os.WriteFile(filepath.Join(l.base, "agents", "claude"), []byte(quits), 0o700); err != nil {
		t.Fatal(err)
	}
	add := appui.AddCard(liveSession, "Fix the upload race")
	if err := l.call(add.Verb, add.Params, nil); err != nil {
		t.Fatal(err)
	}
	read := func() appui.Card {
		t.Helper()
		cards, err := appui.ReadCards(l.machine, l.call)
		if err != nil || len(cards) != 1 {
			t.Fatalf("%d cards, %v", len(cards), err)
		}
		return cards[0]
	}
	was := read()
	c, err := appui.ReadStartChoices(l.call, l.state())
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Start(l.call, l.state(), c.Defaults(appui.NewAgent{Card: &was, Folder: repo}, appui.NewAgent{}))
	if err != nil || s.Note != "" {
		t.Fatalf("started %+v: %v", s, err)
	}
	for end := time.Now().Add(time.Minute); read().Holder != nil; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the agent still holds the card: %+v", read())
		}
	}
	if kept, err := s.Undo(l.call, &was); kept != "" || err != nil {
		t.Fatalf("undo: %q, %v", kept, err)
	}
	if got := read(); got.Holder != nil || got.Stage != was.Stage {
		t.Fatalf("the card is %+v, want %+v", got, was)
	}
}

// TestLiveBoard moves a card through the columns of the board and takes each
// move back, on a real daemon.
func TestLiveBoard(t *testing.T) {
	l := startLive(t, 393, 852)
	if err := appui.Run(l.call, []appui.VerbCall{appui.AddCard(liveSession, "Fix the upload race\nTwo workers take the same job.")}); err != nil {
		t.Fatal(err)
	}
	read := func() appui.Card {
		t.Helper()
		cards, err := appui.ReadCards(l.machine, l.call)
		if err != nil || len(cards) != 1 {
			t.Fatalf("the board has %+v: %v", cards, err)
		}
		return cards[0]
	}
	card := read()
	if card.Column() != appui.ColToDo || card.Title != "Fix the upload race" || !card.MoveTo(appui.ColWorking).Start {
		t.Fatalf("the new card is %+v", card)
	}
	c, err := appui.ReadStartChoices(l.call, l.state())
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Start(l.call, l.state(), c.Defaults(appui.NewAgent{Card: &card, Folder: l.base}, appui.NewAgent{}))
	if err != nil || s.Note != "" || s.Session != liveSession {
		t.Fatalf("started %+v: %v", s, err)
	}
	if err := l.call("set-agent-state", map[string]any{"session": s.Session, "window": s.Window, "state": "working", "harness": "claude-code"}, nil); err != nil {
		t.Fatal(err)
	}
	holds := func(c appui.Card) bool { sess, w, ok := c.Pane(); return ok && w == s.Window && sess == s.Session }
	if card = read(); card.Column() != appui.ColWorking || !holds(card) {
		t.Fatalf("the agent does not hold the card: %+v", card)
	}
	move := func(to appui.Column) {
		t.Helper()
		was := read()
		m := was.MoveTo(to)
		if m.Why != "" || len(m.Do) == 0 {
			t.Fatalf("%v to %v gave %+v", was.Column(), to, m)
		}
		if err := appui.Run(l.call, m.Do); err != nil {
			t.Fatalf("%v to %v: %v", was.Column(), to, err)
		}
		if got := read(); got.Column() != to {
			t.Fatalf("the card is in %v, want %v: %+v", got.Column(), to, got)
		}
		if err := appui.Run(l.call, m.Undo); err != nil {
			t.Fatalf("back from %v: %v", to, err)
		}
		if got := read(); got.Column() != was.Column() || got.Stage != was.Stage || holds(got) != holds(was) || (got.Blocked == nil) != (was.Blocked == nil) {
			t.Fatalf("undo from %v gave %+v, want %+v", to, got, was)
		}
	}
	for _, to := range []appui.Column{appui.ColToDo, appui.ColReview, appui.ColDone} {
		move(to)
	}
	if err := l.call("block-task", map[string]any{"session": liveSession, "id": card.ID, "reason": "The key is missing"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Column() != appui.ColNeedsYou || got.Status() != "The key is missing" {
		t.Fatalf("the blocked card is %+v", got)
	}
	for _, to := range []appui.Column{appui.ColToDo, appui.ColWorking, appui.ColReview, appui.ColDone} {
		move(to)
	}
}

// TestLiveNewSheet starts an agent from the New sheet with a text and one
// touch, sees the first steps, and takes the start back.
func TestLiveNewSheet(t *testing.T) { liveStart(t, false) }

// TestLiveHomeBox does the same from the box on Home.
func TestLiveHomeBox(t *testing.T) { liveStart(t, true) }

func liveStart(t *testing.T, home bool) {
	l := startLive(t, 402, 874)
	if err := os.WriteFile(filepath.Join(l.base, "agents", "claude"), []byte(standInBox), 0o700); err != nil {
		t.Fatal(err)
	}
	tap := func(name string) {
		t.Helper()
		if err := l.tt.Click(name); err != nil {
			t.Fatal(err)
		}
		l.tt.Advance(time.Second)
	}
	shows := func(text string) { t.Helper(); l.until(text, func() bool { return l.tt.HasText(text) }) }
	l.tt.Advance(time.Second)
	box := "What do you need done?"
	if home {
		box = "Describe the work"
		at := l.state().Agents[0]
		if err := l.call("set-agent-state", map[string]any{"session": at.Session, "window": at.Window, "state": "idle", "harness": "aider"}, nil); err != nil {
			t.Fatal(err)
		}
		l.until("Home has an agent", func() bool { return !l.tt.HasText("No agents yet") })
		l.app.SetHome("ask")
		l.tt.Advance(time.Second)
	} else {
		tap("New")
	}
	shows("Claude")
	if err := l.tt.Focus(box); err != nil {
		t.Fatal(err)
	}
	l.tt.Type("Add a dark mode switch")
	l.until("Start can go", func() bool { i, ok := l.tt.AccessNamed("Start"); return ok && !i.Disabled })
	l.tt.Advance(time.Second)
	tap("Start")
	shows("Started Claude")
	shows("Gave it your message")
	var s appui.StartedAgent
	for _, ag := range l.state().Agents {
		if ag.Harness == "claude-code" {
			s = appui.StartedAgent{Session: ag.Session, Window: ag.Window}
		}
	}
	if err := l.call("set-agent-state", map[string]any{"session": s.Session, "window": s.Window, "state": "idle", "harness": "claude-code"}, nil); err != nil {
		t.Fatal(err)
	}
	l.until("the agent gets the message", func() bool { return l.shows(s, "Add a dark mode switch") })
	tap("Undo")
	l.until("the agent is gone", func() bool { return !s.Listed(l.state()) })
}

// TestLiveBoardPage writes a card on the board page, starts an agent on it, sees
// it move when another client changes it, moves it and takes the move back.
func TestLiveBoardPage(t *testing.T) {
	l := startLive(t, 1376, 1032)
	if err := os.WriteFile(filepath.Join(l.base, "agents", "claude"), []byte(standInBox), 0o700); err != nil {
		t.Fatal(err)
	}
	tap := func(name string) {
		t.Helper()
		if err := l.tt.Click(name); err != nil {
			t.Fatal(err)
		}
		l.tt.Advance(time.Second)
	}
	shows := func(text string) { t.Helper(); l.until(text, func() bool { return l.tt.HasText(text) }) }
	stage := func(want appui.Column) {
		t.Helper()
		l.until("the card is in "+want.String(), func() bool {
			cards, err := appui.ReadCards(l.machine, l.call)
			return err == nil && len(cards) == 1 && cards[0].Column() == want
		})
	}
	l.tt.Advance(time.Second)
	tap("More")
	l.until("the board has no tasks", func() bool { _, ok := l.tt.AccessNamed("Board, No cards to do"); return ok })
	tap("Board, No cards to do")
	shows("No cards yet")
	tap("Add a card")
	if err := l.tt.Focus("What do you want done?"); err != nil {
		t.Fatal(err)
	}
	l.tt.Type("Add a dark mode switch")
	l.tt.Advance(time.Second)
	tap("Add")
	shows("More for Add a dark mode switch")
	tap("Start an agent: Add a dark mode switch")
	l.until("Start can go", func() bool { i, ok := l.tt.AccessNamed("Start"); return ok && !i.Disabled })
	tap("Start")
	shows("Started Claude")
	stage(appui.ColWorking)
	tap("Back")
	shows("More for Add a dark mode switch")
	cards, err := appui.ReadCards(l.machine, l.call)
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards %+v: %v", cards, err)
	}
	id := map[string]any{"session": cards[0].Session, "id": cards[0].ID}
	blocked := map[string]any{"session": cards[0].Session, "id": cards[0].ID, "reason": "The key is missing"}
	if err := l.call("block-task", blocked, nil); err != nil {
		t.Fatal(err)
	}
	shows("The key is missing")
	id["clear"] = true
	if err := l.call("block-task", id, nil); err != nil {
		t.Fatal(err)
	}
	l.until("the reason goes", func() bool { return !l.tt.HasText("The key is missing") })
	tap("More for Add a dark mode switch")
	tap("Finished")
	shows("Moved to Finished")
	stage(appui.ColDone)
	tap("Undo")
	stage(appui.ColWorking)
}
