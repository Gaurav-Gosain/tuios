package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestShortAgentSheet(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.OpenInbox("")
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	s.read, s.repo = true, "notes"
	s.agents = []spawnAgent{{id: "codex", cmd: "codex", installed: true}}
	s.machines = []spawnMachine{{name: "local", up: true}}
	s.worktree, s.dirty, s.branchAuto = true, 1, "agent/update-guide"
	s.branch.SetText(s.branchAuto)
	s.base.SetText("main")
	l := m.cockpitLook()
	for _, n := range []int{1, 2} {
		s.attempts = n
		var c *ckCanvas
		c = c.reset(80, 22, l.canvas)
		m.drawSpawnSheet(c, l, 2)
		got := ansi.Strip(c.render())
		for _, want := range []string{"Agent", "Model", "Where it works", "agent/update-guide", "from the task", "1 changed file stays here", "Machine", "local", "Attempts", "Cancel", "Start"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q with %d agents:\n%s", want, n, got)
				break
			}
		}
		for _, h := range s.hits {
			if h.y1 > 24 {
				t.Errorf("hit %s extends to row %d", h.action, h.y1)
			}
		}
	}
}

func TestSpawnNoticeLeavesAttemptsVisible(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.OpenInbox("")
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	s.read, s.repo, s.worktree = true, "notes", true
	s.agents = []spawnAgent{{id: "claude", cmd: "claude", installed: true}}
	s.machines = []spawnMachine{{name: "local", up: true}, {name: "lab", up: true}}
	s.notice = "Write the task first."
	look := m.cockpitLook()
	for _, size := range [][2]int{{80, 22}, {120, 28}} {
		for _, attempts := range []int{1, 2} {
			s.attempts = attempts
			var c *ckCanvas
			c = c.reset(size[0], size[1], look.canvas)
			m.drawSpawnSheet(c, look, 0)
			got := ansi.Strip(c.render())
			if !strings.Contains(got, "Attempts") || !strings.Contains(got, "Cancel") {
				t.Errorf("%v with %d attempts lost a control:\n%s", size, attempts, got)
			}
			found := false
			for row := range strings.SplitSeq(got, "\n") {
				if strings.TrimSpace(row) == s.notice {
					found = true
				}
			}
			if !found {
				t.Errorf("%v with %d attempts needs a separate notice row:\n%s", size, attempts, got)
			}
		}
	}
}

func TestSpawnMoreNeedsAgents(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.OpenInbox("")
	m.CockpitNewAgent()
	s := m.Inbox.ck.spawn
	l := m.cockpitLook()
	draw := func() string {
		var c *ckCanvas
		c = c.reset(160, 48, l.canvas)
		m.drawSpawnSheet(c, l, 0)
		return ansi.Strip(c.render())
	}
	if strings.Contains(draw(), " more ") {
		t.Fatal("The sheet offered an empty agent list.")
	}
	m.applySpawnInfo(spawnInfoMsg{gen: s.gen, folder: s.folder, agents: []spawnAgent{{id: "aider", cmd: "aider"}}})
	for y, line := range strings.Split(draw(), "\n") {
		if x := strings.Index(line, " more "); x >= 0 {
			m.spawnClick(ansi.StringWidth(line[:x])+2, y)
			if !s.list || s.listFor != spAgent || s.dd == nil {
				t.Fatal("More did not open the agent list.")
			}
			return
		}
	}
	t.Fatal("The sheet did not offer the agent list.")
}
