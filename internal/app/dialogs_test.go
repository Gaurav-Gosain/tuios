package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

type dialogCase struct {
	name, title string
	open        func(m *OS)
	answers     []string
	start       string
}

func conflictRow(n int) session.TransferRow {
	return session.TransferRow{ID: "a", Name: "notes.md", State: "conflict", Dst: session.Endpoint{Host: "beta"}, ConflictCount: n,
		Conflicts: []session.ConflictItem{{Rel: "notes.md", DstMTime: 2, SrcMTime: 1}}}
}

func dialogCases() []dialogCase {
	confirm := func(trash bool) func(m *OS) {
		return func(m *OS) {
			m.filePrompt = filePromptState{Kind: filePromptConfirm, Paths: []string{"/work/notes.md"}, Trash: trash}
		}
	}
	conflict := func(n int) func(m *OS) {
		return func(m *OS) {
			m.openCopyDialog(&copyDialog{kind: copyDialogConflict, row: conflictRow(n), rows: copyConflictChoices})
		}
	}
	jump := func(host, name string) func(m *OS) {
		return func(m *OS) {
			m.AttachedHost = "alpha"
			m.OpenJumpAskForTest(host, name)
			m.jumpAsk.paneName = "build log"
		}
	}
	plugin := func(grants ...string) func(m *OS) {
		return func(m *OS) {
			m.setPluginAsks([]session.PluginApprovalAsk{{Name: "Calendar", ID: "calendar", Source: "/work/calendar", Version: "1.2", Grants: grants, Runs: []string{"startup calendar.sh"}}})
		}
	}
	plain := []string{"Allow", "Deny", "Not now"}
	return []dialogCase{
		{"close", "Close session", func(m *OS) {
			m.closeElsewhere = &closeElsewhere{label: "Close session", question: "Close old-spike?", toll: sessionToll{Panes: 2}}
			m.ShowSessionClose = true
		}, []string{"Cancel", "Close session"}, "Cancel"},
		{"delete", "Delete permanently", confirm(false), []string{"Cancel", "Delete permanently"}, "Cancel"},
		{"trash", "Move to trash", confirm(true), []string{"Cancel", "Move to trash"}, "Cancel"},
		{"cancel-copy", "Cancel copy", func(m *OS) { m.openCopyDialog(&copyDialog{kind: copyDialogCancel, row: conflictRow(1)}) }, []string{"Keep copying", "Cancel the copy"}, "Keep copying"},
		{"conflict", "File is there", conflict(1), []string{"Skip", "Keep both", "Replace"}, "Skip"},
		{"conflicts", "File is there", conflict(3), []string{"Skip", "Keep both", "Replace", "[ ] Same answer for all files"}, "Skip"},
		{"drop", "Dropped file", func(m *OS) {
			m.openCopyDialog(&copyDialog{kind: copyDialogDrop, drop: &dropAsk{paths: []string{"/work/notes.md"}, host: "beta", size: 1024}})
		}, []string{"Cancel", "Paste the text", "Send"}, "Cancel"},
		{"send-host", "Send to host", func(m *OS) { m.openSendHosts(session.Endpoint{}, "notes.md", []string{"alpha", "beta"}) }, []string{"alpha", "beta"}, "alpha"},
		{"plugin", "Plugin approval", plugin("read"), plain, "Not now"},
		{"plugin-admin", "Plugin approval", plugin("read", "write", "admin"), plain, "Not now"},
		{"jump", "Switch session", jump("beta", "main"), []string{"Stay here", "Go to main on beta"}, "Stay here"},
		{"jump-long", "Switch session", jump("beta", "deployment-integration-2026-west"), []string{"Stay here", "Go to deployment"}, "Stay here"},
		{"integration", "Agent integration", func(m *OS) {
			m.integrationAsk = integrationAsk{open: true, verb: agentInstall, st: integration.Status{Name: "Claude Code"}, paths: []string{"~/.claude/settings.json"}}
		}, []string{"Install", "Not now"}, "Install"},
		{"simple", "Simple controls", func(m *OS) {
			m.handleSimpleOverrides(simpleOverridesMsg{overrides: []config.ProfileOverride{{Path: []string{"dock", "left"}, Label: "The left side of the dock"}}})
		}, []string{"Use the Simple values", "Keep my settings"}, "Keep my settings"},
		{"quit", "Quit TUIOS", func(m *OS) { m.OpenQuitMenu() }, []string{"Quit", "Cancel"}, "Quit"},
		{"quit-session", "Session: work", func(m *OS) {
			m.IsDaemonSession = true
			m.OpenQuitMenu()
		}, []string{"Detach", "Kill and quit"}, "Detach"},
		{"quit-empty", "Quit TUIOS", func(m *OS) { m.ShowQuitMenu = true }, nil, ""},
		{"unlock", "Worktree lock", func(m *OS) {
			m.worktreeUnlock = worktreeUnlockState{open: true, session: "fix-login", branch: "fix-login", path: "/work/fix-login", stale: true}
		}, []string{"No", "Yes, unlock"}, "No"},
		{"rename", "Rename workspace 1", func(m *OS) { m.BeginRenameWorkspace(1) }, nil, ""},
		{"new-file", "New file or folder", func(m *OS) { m.filePrompt = filePromptState{Kind: filePromptCreate, Dir: "/work"} }, nil, ""},
		{"send-folder", "Send to folder", func(m *OS) {
			d := &copyDialog{kind: copyDialogSendDir, name: "notes.md", host: "beta"}
			d.input.Set(transferReceiveDir)
			m.transfers.dialog = d
		}, nil, ""},
		{"new-worktree", "New worktree", func(m *OS) { m.worktreePrompt.RepoRoot = "/work/api" }, nil, ""},
		{"secret", "Secret", func(m *OS) {
			m.askpass.open = &session.AttentionItem{Session: "work", Name: "shell", Secret: &session.SecretAsk{Kind: "password", Prompt: "Password for beta:", Program: "ssh beta"}}
		}, nil, ""},
	}
}

func dialogScreen(t *testing.T, w, h int, c dialogCase) (*OS, []string) {
	t.Helper()
	m := newNarrowOS(t, w, h)
	m.SessionName = "work"
	c.open(m)
	return m, strings.Split(ansi.Strip(string(m.composeView())), "\n")
}

func lineWith(lines []string, want string) int {
	for i, l := range lines {
		if strings.Contains(l, want) {
			return i
		}
	}
	return -1
}

// TestDialogsShowEveryAnswer: on a small and on a normal screen, each dialog
// shows its title, all its answers and its key hints, and the cursor starts on
// the expected answer.
func TestDialogsShowEveryAnswer(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {100, 30}} {
		for _, c := range dialogCases() {
			_, lines := dialogScreen(t, size[0], size[1], c)
			text := strings.Join(lines, "\n")
			if lineWith(lines, c.title) < 0 {
				t.Errorf("%s at %v: no title %q\n%s", c.name, size, c.title, text)
			}
			for _, a := range c.answers {
				if lineWith(lines, a) < 0 {
					t.Errorf("%s at %v: no answer %q\n%s", c.name, size, a, text)
				}
			}
			if lineWith(lines, "esc ") < 0 {
				t.Errorf("%s at %v: no hint for Escape\n%s", c.name, size, text)
			}
			if len(c.answers) == 0 {
				continue
			}
			if i := lineWith(lines, "▎"); i < 0 || !strings.Contains(lines[i], c.start) {
				t.Errorf("%s at %v: the cursor is not on %q\n%s", c.name, size, c.start, text)
			}
			if lineWith(lines, "choose") < 0 {
				t.Errorf("%s at %v: no hint for Enter\n%s", c.name, size, text)
			}
		}
	}
}

// TestDialogsHaveAnEmptyRowAroundTheText: a dialog with room has one empty row
// under its title and one above its key hints.
func TestDialogsHaveAnEmptyRowAroundTheText(t *testing.T) {
	for _, c := range dialogCases() {
		_, lines := dialogScreen(t, 100, 30, c)
		text := strings.Join(lines, "\n")
		first := lineWith(lines, c.title)
		last := lineWith(lines, "esc cancel")
		if last < 0 {
			last = lineWith(lines, "esc ")
		}
		if first < 0 || last <= first {
			t.Fatalf("%s: no title or no hints\n%s", c.name, text)
		}
		from := len([]rune(lines[first][:strings.Index(lines[first], c.title)])) - 1
		to := len([]rune(lines[last][:strings.Index(lines[last], "esc ")]))
		empty := func(y int) bool {
			r := []rune(lines[y])
			return strings.TrimSpace(string(r[min(from, len(r)):min(to, len(r))])) == ""
		}
		if !empty(first+1) || empty(first+2) {
			t.Errorf("%s: want one empty row under the title\n%s", c.name, text)
		}
		if !empty(last-1) || empty(last-2) {
			t.Errorf("%s: want one empty row above the hints\n%s", c.name, text)
		}
	}
}

// TestJumpAskNamesTheHost: a long session name is cut, and the machine that
// the client goes to stays on the question and on the answer.
func TestJumpAskNamesTheHost(t *testing.T) {
	for _, c := range dialogCases() {
		if c.name != "jump-long" {
			continue
		}
		_, lines := dialogScreen(t, 40, 12, c)
		for _, want := range []string{"on beta?", "on beta "} {
			if lineWith(lines, want) < 0 {
				t.Errorf("no %q\n%s", want, strings.Join(lines, "\n"))
			}
		}
	}
}

// TestCopyDialogEnterChangesNothing: Enter without a move does not replace a
// file and does not send one.
func TestCopyDialogEnterChangesNothing(t *testing.T) {
	var choices []any
	m := newNarrowOS(t, 80, 24)
	m.transfers.call = func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		choices = append(choices, verb, params["choice"])
		return json.RawMessage("{}"), nil
	}
	m.applyDropProbe(dropProbeMsg{ask: dropAsk{paths: []string{"/work/notes.md"}, host: "beta"}})
	if cmd := m.CopyDialogKey("enter", ""); cmd != nil {
		cmd()
	}
	if len(choices) > 0 {
		t.Errorf("Enter on a dropped file ran %v", choices)
	}
	m.openCopyDialog(&copyDialog{kind: copyDialogConflict, row: conflictRow(1), rows: copyConflictChoices})
	if cmd := m.CopyDialogKey("enter", ""); cmd != nil {
		cmd()
	}
	if len(choices) != 2 || choices[1] != "skip" {
		t.Errorf("Enter on a conflict ran %v, want skip", choices)
	}
}

// TestPluginApprovalScrolls: on a small screen the details scroll and the
// answers stay.
func TestPluginApprovalScrolls(t *testing.T) {
	for _, c := range dialogCases() {
		if c.name != "plugin-admin" {
			continue
		}
		m, before := dialogScreen(t, 40, 12, c)
		m.pluginApproval.openedAt = time.Time{}
		m.PluginApprovalKey("pgdown", "")
		m.MarkAllDirty()
		after := strings.Split(ansi.Strip(string(m.composeView())), "\n")
		if lineWith(before, "Lines 1 to") < 0 || lineWith(after, "Lines 1 to") >= 0 || lineWith(after, "Lines ") < 0 {
			t.Errorf("Page Down did not scroll\n%s\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
		}
		if lineWith(after, "Not now") < 0 {
			t.Errorf("the answers scrolled away\n%s", strings.Join(after, "\n"))
		}
	}
}
