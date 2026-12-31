//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/transfer"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func TestParitySessions(t *testing.T) {
	p := paritySetup(t)
	for _, name := range []string{"One", "Two", "Three"} {
		p.session(name, 1)
	}
	p.mount(true)
	p.wait("three sessions", func() bool { return len(p.st.Sessions.Peek()) == 3 })
	ids := slices.Clone(p.st.Sessions.Peek())
	for _, id := range strings.Fields("session.next next_session session.previous prev_session last_session") {
		p.st.Select(ids[0])
		p.tt.Frame()
		p.st.Select(ids[1])
		p.tt.Frame()
		n := 0
		if strings.Contains(id, "next") {
			n = 2
		}
		p.check(parityRow{id, "First then second session selected", "", fmt.Sprintf("Show session %d", n+1), func() bool { return p.st.Selected.Peek() == ids[n] }})
	}
	for _, id := range []string{"session.new", "new_session", "session.newHome"} {
		before := slices.Clone(p.st.Sessions.Peek())
		p.check(parityRow{id, "Active session", "", "Create and select a new session in home", func() bool {
			d := p.data()
			return len(p.st.Sessions.Peek()) == len(before)+1 && !slices.Contains(before, p.st.Selected.Peek()) && d.WorkDir() == p.home
		}})
	}
	for _, id := range []string{"session.close", "kill_session_next", "prefix_close_session"} {

		old := p.st.Selected.Peek()
		p.check(parityRow{id, "Idle session, peers available", "", "Remove it and show another session", func() bool { return p.st.Session(old) == nil && p.current() != nil }})
	}
	p.session("Spaces", 1)
	p.selectName("Spaces", 1)
	s := p.current()
	newDaemonWindow(t, p.vc, "Spaces", "Second", p.home, "exec cat", 2)
	p.wait("two workspaces", func() bool { return len(p.data().Workspaces) == 2 && p.data().Workspace == 2 })
	for _, id := range []string{"workspace.next", "workspace.previous", "next_workspace", "prev_workspace", "workspace.new", "new_workspace"} {
		from := p.data().Workspace
		n := 3 - from
		if strings.Contains(id, "new") {
			n = 3
			if from == 3 {
				n = 4
			}
		}
		p.check(parityRow{id, fmt.Sprintf("Workspace %d, panes on 1 and 2", from), "", fmt.Sprintf("Show workspace %d", n), func() bool { return p.data().Workspace == n }})
	}
	p.st.ShowWorkspace(s.ID, 1)
	p.wait("first workspace", func() bool { return p.data().Workspace == 1 })
	for _, id := range []string{"text.bigger", "text.smaller", "text.reset", "toggle_focus_follows_mouse", "sidebar.toggle"} {
		v := p.pr.Settings.Peek()
		if id == "text.reset" {
			v.FontSize = settings.Default().FontSize + 2
			p.pr.Settings.Set(v)
		}
		side := p.sh.SidebarShown.Peek()
		target := map[string]float32{"text.bigger": v.FontSize + 1, "text.smaller": v.FontSize - 1, "text.reset": settings.Default().FontSize}[id]
		want := fmt.Sprintf("Set font size to %.0f", target)
		if id == "sidebar.toggle" {
			want = "Toggle sidebar visibility"
		}
		if id == "toggle_focus_follows_mouse" {
			want = "Invert focus on hover"
		}
		p.check(parityRow{id, "Terminal active", "", want, func() bool {
			next := p.pr.Settings.Peek()
			switch id {
			case "sidebar.toggle":
				return p.sh.SidebarShown.Peek() != side
			case "toggle_focus_follows_mouse":
				return next.FocusFollowsMouse != v.FocusFollowsMouse
			default:
				return next.FontSize == target
			}
		}})
	}
}

func TestParityViews(t *testing.T) {
	p := paritySetup(t)
	p.session("Demo", 2)
	p.session("Other", 1)
	p.mount(true)
	p.selectName("Demo", 2)
	for _, r := range []struct{ ids, page string }{
		{"settings.open prefix_settings", "general"}, {"prefix_agents_settings", "agents"}, {"host.add add_machine", "machines"}, {"theme.pick theme_picker", "appearance"},
	} {
		for _, id := range strings.Fields(r.ids) {
			p.reset()
			p.ch.prefs.Page.Set("general")
			p.check(parityRow{id, "Settings closed", "", "Present " + r.page + " settings", func() bool { return p.page == r.page }})
		}
	}
	for _, r := range []struct {
		ids, want string
		ok        func() bool
	}{
		{"prefix_help gui_keys help.keys", "Show shortcuts", func() bool { return p.ch.start.Help.Peek() }},
		{"prefix_keybinds", "Open keyboard settings", func() bool { return p.page == "keys" }},
		{"palette.open prefix_command_palette", "Open command search", p.ch.palette.Open.Peek},
		{"goto_picker", "Open the jump list", p.ch.gotoP.Open.Peek},
		{"prefix_session_switcher", "Limit jump list to sessions", func() bool { return p.ch.gotoP.Open.Peek() && p.ch.gotoP.Query.Peek() == "# " }},
		{"prefix_workspace_switcher", "Limit jump list to workspaces", func() bool { return p.ch.gotoP.Open.Peek() && p.ch.gotoP.Query.Peek() == "! " }},
		{"agents.new new_agent", "Show the agent task form", p.ch.spawn.Open.Peek},
		{"agents.toggle prefix_inbox", "Show Agents", p.ag.Open.Peek},
		{"files.toggle prefix_explore prefix_file_search", "Show the files tree", func() bool { return p.mode.Peek() == "files" && p.tt.HasText("Files") }},
		{"changes.toggle prefix_review agent_review", "Show changes", func() bool { return p.mode.Peek() == "review" && p.Review().Open.Peek() }},

		{"fan.compare", "Show comparison", func() bool { return p.mode.Peek() == "compare" && p.compareView != nil }},
		{"inbox_ship", "Show the commit sheet", func() bool { return p.mode.Peek() == "review" && p.Review().ShipOpen.Peek() }},
		{"usage.toggle", "Show usage", p.ch.usage.Shown.Peek},
		{"learn.tour", "Start the tour", func() bool { return p.ch.start.Step.Peek() >= 0 }},
		{"gui_celebrate view.celebrate", "Show confetti", p.ch.party.Live.Peek},

		{"scrollback.open", "Show the current pane history", func() bool {
			return p.scrollBrowser != nil && p.scrollBrowser.Open.Peek() && p.scrollBrowser.Pane.Peek() == p.data().Focus
		}},
	} {
		for _, id := range strings.Fields(r.ids) {
			p.reset()

			p.check(parityRow{id, "Two panes, terminal active", "", r.want, r.ok})

			if id == "usage.toggle" && p.ch.usage.Shown.Peek() {
				p.ch.usage.Toggle()
			}
		}
	}
	p.reset()
	p.check(parityRow{"gui_pane_picker", "Two sessions", "", "Arm the pane numbers", func() bool { return p.router.Menu.Peek() == "labels" }})
	p.router.Cancel()
	for _, id := range []string{"choose_tree", "navigator.open", "all_windows"} {
		p.reset()
		p.navMounted.Set(false)
		p.tt.Frame()
		p.check(parityRow{id, "Two sessions", "", "List panes in the requested scope", func() bool {
			if !p.navMounted.Peek() || p.nv == nil {
				return false
			}
			count := 0
			for _, r := range p.nv.Rows() {
				if !r.Head {
					count++
				}
			}
			if id == "all_windows" {
				return count == 2
			}
			return count == 3
		}})
	}
	p.reset()
	conf := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "tuios", "config.toml")
	if !strings.HasPrefix(conf, os.TempDir()+"/") {
		t.Fatal("Expected the test configuration path.")
	}
	if err := os.MkdirAll(filepath.Dir(conf), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf, []byte("[keybindings]\nleader_key = \"ctrl+g\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p.check(parityRow{"reload_config", "The test file changes the leader to Ctrl+G", "", "Set the active leader to Ctrl+G", func() bool { return p.router.Leader() == "ctrl+g" }})
	for _, id := range []string{"gui_quit", "app.quit"} {
		p.quit = false
		p.check(parityRow{id, "Client open", "", "Request client exit", func() bool { return p.quit }})
	}
}

func TestParityDialogs(t *testing.T) {
	p := paritySetup(t)
	p.session("Demo", 2)
	p.mount(true)
	p.selectName("Demo", 2)
	for _, r := range []struct{ ids, kind string }{
		{"session.newWorktree", "branch name"}, {"project.open", "folder"}, {"set_accent pane.color", "pane color"},
		{"kill_session_quit", "end and quit confirmation"}, {"restart_daemon", "restart confirmation"},
	} {
		for _, id := range strings.Fields(r.ids) {
			p.reset()
			p.check(parityRow{id, "Session with two panes", "", "Ask for " + r.kind, func() bool {
				q := p.ch.asker.Shown.Peek()
				return q != nil && q.Title != "" && p.tt.HasText(q.Title) && ((q.RunText != nil && !strings.Contains(r.kind, "confirmation")) || (q.Run != nil && strings.Contains(r.kind, "confirmation")))
			}})
			if q := p.ch.asker.Shown.Peek(); q != nil {
				t.Log(id, q.Title)
				if id == "set_accent" || id == "pane.color" {
					p.tt.Type("violet")
					p.tt.Key(0, ui.KeyEnter)
					p.tt.Frame()
					t.Log("pane color confirmation", p.tt.HasText("Pane accent set to violet"))
				}
			}
		}
	}
	p.reset()
	if _, err := p.vc.Call("popup", map[string]any{"session": "Demo", "command": []string{"/bin/sh", "-c", "exec cat"}}); err != nil {
		t.Fatal(err)
	}
	p.wait("popup", func() bool { return len(p.data().Popups) == 1 })
	p.check(parityRow{"popup.close", "One popup", "", "Remove the popup", func() bool { return len(p.data().Popups) == 0 }})
	for _, r := range []struct{ id, key, kind, value string }{
		{"prefix_rename_window", "ctrl+b r", "pane", "Worker"}, {"window_prefix_rename", "ctrl+b t r", "pane", "Runner"},
		{"workspace_prefix_rename", "ctrl+b w r", "workspace", "Notes"},
		{"session.space", "", "project", "Team"}, {"space.rename", "", "project", "Lab"},
		{"set_session_accent", "", "color", "blue"}, {"session.color", "", "color", "green"},
		{"session.rename", "", "session", "Demo2"}, {"rename_session", "", "session", "Demo3"},
	} {
		p.reset()
		p.check(parityRow{r.id, "Session with two panes", r.key + " > " + r.value, "Set " + r.kind + " to " + r.value, func() bool {
			d := p.data()
			switch r.kind {
			case "project":
				return d.Project == r.value
			case "color":
				return d.Accent == r.value
			case "session":
				return d.Name == r.value
			case "pane":
				return slices.ContainsFunc(d.Panes, func(x proto.Pane) bool { return x.ID == d.Focus && x.Title == r.value })
			default:
				return slices.ContainsFunc(d.Workspaces, func(x proto.Workspace) bool { return x.N == d.Workspace && x.Name == r.value })
			}
		}})

	}
}

func TestParityTerminal(t *testing.T) {
	p := paritySetup(t)
	p.session("Terminal", 1)
	id := newDaemonWindow(t, p.vc, "Terminal", "Input", p.home, "stty raw -echo; printf 'Sample line\\r\\nSample line\\r\\nhttps://example.invalid/\\r\\n'; exec tee input.txt", 1)
	p.mount(true)
	p.selectName("Terminal", 2)
	p.focus(id)
	pane := p.panes.Pane(id)
	p.wait("live terminal", func() bool {
		return pane.State.Peek() == term.Live && strings.Contains(pane.Terminal().Text(), "Sample")
	})
	p.check(parityRow{"find.open", "Two occurrences of Sample", "", "Show Find", func() bool { _, ok := p.tt.Find(locales.FindLabel()); return ok }})
	p.tt.Type("Sample")
	p.wait("two matches", func() bool { return p.tt.HasText("of 2") })
	for _, act := range []string{"find.next", "find.previous"} {
		prev := p.tt.HasText("1 of 2")
		p.check(parityRow{act, "Search for Sample", "", "Switch between two matches", func() bool { return prev && p.tt.HasText("2 of 2") || !prev && p.tt.HasText("1 of 2") }})
	}
	p.tt.Key(0, ui.KeyEscape)
	for _, act := range []string{"gui_copy_mode", "prefix_selection", "hints", "multi_copy_mode"} {
		if act == "multi_copy_mode" {
			p.panes.MultifocusAll(p.data().ID, p.current().Panes.Peek())
		}
		p.check(parityRow{act, "Two panes with a URL", "", "Enter " + strings.ReplaceAll(act, "_", " "), func() bool {
			if act == "multi_copy_mode" {
				return pane.Copying() && p.panes.Pane(p.data().Panes[0].ID).Copying()
			}
			return pane.Copying()
		}})
		p.panes.ClearMultifocus()
		p.tt.Key(0, ui.KeyEscape)
		p.tt.Frame()
	}
	p.check(parityRow{"prefix_scrollback", "Terminal with output", "", "Show scrollback", func() bool { return p.tt.HasText(locales.ScrollbackTitle()) }})
	p.tt.Key(0, ui.KeyEscape)
	input := func() string { b, _ := os.ReadFile(filepath.Join(p.home, "input.txt")); return string(b) }
	p.check(parityRow{"send_prefix", "Raw terminal", "ctrl+b ctrl+b", "Deliver byte 02", func() bool { return strings.Contains(input(), "\x02") }})
	if _, err := p.vc.Call("set-buffer", map[string]any{"data": "sample-buffer"}); err != nil {
		t.Fatal(err)
	}
	p.check(parityRow{"paste_buffer", "Named text in latest buffer", "", "Receive sample-buffer", func() bool { return strings.Contains(input(), "sample-buffer") }})
	copyMods := "view ctrl+shift+"
	if runtime.GOOS == "darwin" {
		copyMods = "view cmd+"
	}
	p.tt.SetClipboard("sample-paste")
	p.check(parityRow{"gui_paste", "Tester holds sample-paste", copyMods + "v", "Receive sample-paste", func() bool { return strings.Contains(input(), "sample-paste") }})
	for _, node := range p.tt.AccessAll() {
		if node.Name != "Terminal" {
			continue
		}
		b := node.Bounds
		p.tt.Drag(ui.Point{X: b.X + 2, Y: b.Y + 10}, ui.Point{X: b.X + 126, Y: b.Y + 10})
		if strings.Contains(pane.Terminal().Selection().Text, "Sample") {
			break
		}
	}
	sel := pane.Terminal().Selection().Text
	t.Logf("selected %q", sel)
	p.tt.SetClipboard("old")
	p.check(parityRow{"gui_copy", "Selected terminal line", copyMods + "c", "Copy the selected Sample text to tester", func() bool { return strings.Contains(sel, "Sample") && p.tt.Clipboard() == sel }})
	pane.Terminal().ClearSelection()
	t.Setenv("TMPDIR", t.TempDir())
	p.tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, makeLakePNG()))))
	p.check(parityRow{"paste_image", "PNG on tester clipboard", "", "Write PNG and deliver its path", func() bool {
		files, _ := filepath.Glob(filepath.Join(os.TempDir(), "guios-paste", "*.png"))
		return len(files) == 1 && strings.Contains(input(), filepath.Base(files[0]))
	}})
	shots := func() int64 {
		var n int64
		_ = filepath.WalkDir(p.home, func(path string, d os.DirEntry, err error) error {
			if d != nil && strings.HasSuffix(path, ".png") {
				if st, err := d.Info(); err == nil && st.Size() > 0 {
					n = max(n, st.ModTime().UnixNano())
				}
			}
			return nil
		})
		return n
	}
	for _, act := range []string{"screenshot_window", "prefix_screenshot"} {
		before := shots()
		p.check(parityRow{act, "Active terminal", "", "Write a new screenshot under home", func() bool { return shots() > before }})
	}
}

func TestParityAgents(t *testing.T) {
	p := paritySetup(t)
	p.session("Atlas", 1)
	w := newDaemonWindow(t, p.vc, "Atlas", "Cache", p.home, "exec cat", 1)
	done := newDaemonWindow(t, p.vc, "Atlas", "Tests", p.home, "exec cat", 1)
	for _, a := range []struct{ w, state, msg string }{{w, "working", "Check stale tiles"}, {done, "done", "All checks passed"}} {
		if _, err := p.vc.Call("set-agent-state", map[string]any{"session": "Atlas", "window": a.w, "harness": "claude", "state": a.state, "message": a.msg}); err != nil {
			t.Fatal(err)
		}
	}
	p.mount(true)
	p.selectName("Atlas", 3)
	p.focus(w)
	question := "When should cached tiles expire?"
	answer := askRemoteOrLocal(t, p.hub, "Atlas", w, question, []string{"15 minutes", "1 hour", "1 day"})
	p.wait("question", func() bool { p.ag.RefreshNow(); return p.ag.NeedsCount.Peek() > 0 && len(p.ag.Rows.Peek()) >= 2 })
	key := func(win string) string { return "\x00Atlas\x00" + win }
	selected := func(win string) bool { r, ok := p.ag.SelectedRow(); return ok && r.Window == win }
	for _, act := range []string{"prefix_next_attention", "prefix_jump_notif", "session.attention"} {
		p.reset()
		p.ag.Select(key(done))
		p.check(parityRow{act, "Finished agent selected, another waiting", "", "Show the waiting question", func() bool { return selected(w) && p.tt.HasText(question) }})
	}
	p.ag.Select(key(w))
	p.openMode("agents")
	p.check(parityRow{"agent_snooze", "One waiting agent", "", "Remove the question from the attention count", func() bool { return p.ag.NeedsCount.Peek() == 0 }})
	p.ag.UnsnoozeRow(key(w))
	p.ag.Select(key(w))
	if err := p.tt.Click("Board"); err != nil {
		t.Fatal(err)
	}
	p.wait("question on board", func() bool {
		return p.tt.HasText("Agents board") && p.tt.HasText("Needs you") && p.tt.HasText(question) && p.tt.HasText("Done")
	})
	p.shot("agent-board")
	if err := p.tt.Click("List view"); err != nil {
		t.Fatal(err)
	}
	p.wait("answer options", func() bool { return p.tt.HasText("1 hour") })
	p.tt.Advance(agents.AskSettle)
	p.tt.Frame()
	p.shot("agent-question")
	if err := p.tt.Click("1 hour"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-answer:
		if got != "1 hour" {
			t.Fatal(got)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("answer missing")
	}
	p.wait("answer applied", func() bool { p.ag.RefreshNow(); return p.ag.NeedsCount.Peek() == 0 })
	p.shot("agent-answered")
	for _, act := range []string{"next_agent", "prev_agent", "prefix_next_finished", "prefix_last_message"} {
		p.ag.Select(key(w))
		p.check(parityRow{act, "Two agents, first selected", "", "Select the finished agent", func() bool { return selected(done) }})
	}
	for _, act := range []string{"open_mailbox", "prefix_mail"} {
		p.ag.OpenViewMode("list")
		p.check(parityRow{act, "Agents list", "", "Show mail", func() bool { return p.ag.ViewMode.Peek() == "mail" }})
	}
	for _, act := range []string{"agents.artifacts", "inbox_artifact"} {
		p.ag.ActiveTab.Set("conversation")
		p.check(parityRow{act, "Conversation selected", "", "Open artifacts", func() bool { return p.ag.ActiveTab.Peek() == "artifacts" }})
	}
	p.ag.Select(key(done))
	p.ag.OpenViewMode("list")
	p.ag.Filter.Set("all")
	for _, act := range []string{"inbox_mark", "inbox_mark_all"} {
		p.ag.ClearMarks()
		p.ag.StatusText.Set("")
		p.check(parityRow{act, "Done row selected", "", "Mark agents for bulk actions", func() bool { return p.tt.HasText("marked") }})
		t.Log(act, p.ag.StatusText.Peek())
	}
	p.check(parityRow{"inbox_sort", "All agents", "", "Change agent grouping", func() bool { return p.tt.HasText("Grouped by") }})
	t.Log("Agent filter", p.ag.Filter.Peek())
	p.ag.Filter.Set("all")
	p.ag.Select(key(w))
	p.ag.Select(key(w))
	p.ag.ActiveTab.Set("conversation")
	p.check(parityRow{"inbox_filter", "All agents", "", "Change the agent filter", func() bool { return p.ag.Filter.Peek() != "all" }})
	p.ag.Filter.Set("all")
	p.check(parityRow{"agent_subagents", "Active agent", "", "Expand subagents", func() bool { return p.tt.HasText("Subagents") }})
	p.check(parityRow{"reply.mention", "Agent selected", "", "Open the mention field", func() bool { return p.ag.AttachOpen.Peek() }})
	img := filepath.Join(p.home, "map.png")
	if err := os.WriteFile(img, makeLakePNG(), 0600); err != nil {
		t.Fatal(err)
	}
	p.ag.AddAttachment(img)
	p.check(parityRow{"reply.preview", "Image attached to a reply", "", "Preview the attachment", func() bool { return p.lookMounted.Peek() }})
	t.Log("Reply preview mode", p.mode.Peek())
	p.reset()
	p.ag.Select(key(done))
	p.check(parityRow{"agent_reply", "Focus Cache, select Tests", "", "Show the reply box for Cache", func() bool { return p.ag.Open.Peek() && selected(w) }})
}

func TestParityOther(t *testing.T) {
	p := paritySetup(t)
	p.session("Demo", 2)
	p.mount(true)
	p.selectName("Demo", 2)
	p.check(parityRow{"conversation.resume", "Palette closed", "", "Open conversation search", p.ch.palette.Open.Peek})
	p.reset()
	pid := p.data().Focus
	orig := p.st.Pane(pid).Data.Peek().PID
	p.check(parityRow{"pane.restart", "Running process", "", "Replace the process", func() bool {
		x := p.st.Pane(pid)
		return x != nil && x.Data.Peek().PID != 0 && x.Data.Peek().PID != orig
	}})
	p.check(parityRow{"toggle_scratch", "No scratch pane", "", "Show a scratch terminal", func() bool { return len(p.data().Scratch) > 0 }})
	p.check(parityRow{"app.quitAll", "Active session", "", "Ask to end all sessions", func() bool { return p.ch.asker.Shown.Peek() != nil }})
	for _, r := range []struct{ ids, label string }{
		{"cli.install", "Install the command"}, {"machine.forwards", "Port forwards"},
		{"learn.tutor", "Tutor"},
		{"rightSidebar.toggle prefix_toggle_other_rail", "Right sidebar"}, {"edit_theme theme.edit", "Edit theme"},
		{"edit_scrollback", "Edit scrollback"}, {"look_picker", "Choose a look"}, {"open_keybind_presets", "Key presets"}, {"pick_path", "Pick a path"},
		{"prefix_debug toggle_logs debug_prefix_logs toggle_cache_stats debug_prefix_cache", "Debug"}, {"debug_prefix_showkeys", "Show keys"},
		{"prefix_tape toggle_tape_manager tape_prefix_review", "Tapes"}, {"prefix_toggle_spotlight", "Spotlight"}, {"set_note", "Session note"},
		{"start_screensaver", "Screensaver"}, {"toggle_calm", "Calm"}, {"toggle_pip", "Picture in picture"}, {"prefix_transfers", "Transfers"},
	} {
		for _, id := range strings.Fields(r.ids) {
			p.reset()

			p.check(parityRow{id, "Demo session", "", "Show " + r.label, func() bool { return p.tt.HasText(r.label) }})
			if p.page != "" || p.mode.Peek() != "" {
				t.Log(id, p.page, p.mode.Peek())
			}
		}
	}
}

func TestParityOldKeys(t *testing.T) {
	p := paritySetup(t)
	p.session("Keys", 2)
	p.mount(true)
	p.selectName("Keys", 2)
	before := p.sh.SidebarShown.Peek()
	p.check(parityRow{"prefix_toggle_sidebar", "Terminal active", "ctrl+b b", "Toggle sidebar visibility", func() bool { return p.sh.SidebarShown.Peek() != before }})
	p.check(parityRow{"new_worktree", "Session selected", "ctrl+b U", "Request a branch name", func() bool { q := p.ch.asker.Shown.Peek(); return q != nil && q.Title == locales.WorktreeTitle() }})
	p.reset()
	p.press("ctrl+b")
	p.check(parityRow{"prefix_exit_mode", "Leader active", "esc", "Cancel the leader", func() bool { return !p.router.Armed.Peek() }})
	for _, pair := range []struct{ id, key string }{{"app_quit", "q"}, {"app_close_window", "d"}} {
		p.quit = false
		p.check(parityRow{pair.id, "One window", "ctrl+b " + pair.key, "Request exit from the window", func() bool { return p.quit }})
	}
	for _, id := range []string{"resize_width_50", "resize_height_50"} {
		horizontal := id == "resize_width_50"
		p.layoutMode("bsp")
		if p.tree().Row != horizontal {
			p.arrange("rotate", "", func() bool { return p.tree().Row == horizontal })
		}
		l := p.tree()
		p.st.Arrange(proto.ArrangeParams{Session: p.data().ID, Op: "split.ratio", Pane: l.A.Pane, Target: l.B.Pane, Ratio: .7})
		p.wait("unequal split", func() bool { return p.tree().Ratio > .6 })
		p.check(parityRow{id, "Unequal split", "", "Give the pane half the available space", func() bool { return p.tree().Ratio == .5 }})
	}
	newDaemonWindow(t, p.vc, "Keys", "Second", p.home, "exec cat", 2)
	p.wait("second workspace", func() bool { return p.data().Workspace == 2 })
	p.check(parityRow{"last_workspace", "Workspace 2 after 1", "", "Return to workspace 1", func() bool { return p.data().Workspace == 1 }})
	p.check(parityRow{"close_workspace", "Two occupied workspaces", "", "Close one workspace", func() bool { return len(p.data().Workspaces) == 1 || p.ch.asker.Shown.Peek() != nil }})
}
