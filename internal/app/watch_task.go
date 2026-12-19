package app

import (
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/watchtask"
	"tuios.dev/progstatus"
)

func (m *OS) watchTaskPaletteItems() []CommandPaletteItem {
	if m.UserConfig == nil {
		return nil
	}
	var items []CommandPaletteItem
	for _, t := range m.UserConfig.Tasks.Watch {
		if strings.TrimSpace(t.Name) == "" || strings.TrimSpace(t.Cmd) == "" {
			continue
		}
		items = append(items, CommandPaletteItem{
			Name:     "Run task " + printableTitle(t.Name),
			Shortcut: "opens a pane",
			Also:     "watch " + t.Cmd,
			Category: "Session",
			Action: func(m *OS) (*OS, tea.Cmd) {
				m.StartWatchTask(t)
				return m, nil
			},
		})
	}
	return items
}

// StartWatchTask opens a pane that runs the [[tasks.watch]] entry t.
func (m *OS) StartWatchTask(t config.WatchTask) {
	self, err := os.Executable()
	if err != nil {
		self = "tuios"
	}
	dir := t.Cwd
	if rest, ok := strings.CutPrefix(dir, "~"); ok && (rest == "" || rest[0] == '/') {
		if home, err := os.UserHomeDir(); err == nil {
			dir = home + rest
		}
	}
	if dir == "" {
		dir = m.locateDir()
	}
	argv := []string{self, "task", t.Name, "--here", "--cwd", dir}
	for _, p := range t.Watch {
		argv = append(argv, "--on", p)
	}
	argv = append(argv, "--", t.Cmd)
	m.AddWindowIn(dir, t.Name, argv...)
}

func taskStatus(w *terminal.Window) (sessiontree.ProgramRecord, bool) {
	if w == nil {
		return sessiontree.ProgramRecord{}, false
	}
	for _, r := range w.ProgramStatus {
		if r.App == watchtask.App {
			return r, true
		}
	}
	return sessiontree.ProgramRecord{}, false
}

func taskStatusWords(r sessiontree.ProgramRecord) string {
	switch progstatus.State(r.State) {
	case progstatus.Working:
		return "running"
	case progstatus.Done:
		return "passed"
	case progstatus.Error:
		if r.Msg != "" {
			return "failed, " + printableTitle(r.Msg)
		}
		return "failed"
	case progstatus.Idle:
		return "stopped"
	}
	return ""
}

func taskStatusMark(r sessiontree.ProgramRecord) string {
	return agentStateIndicator(programAgentState(r.State))
}
