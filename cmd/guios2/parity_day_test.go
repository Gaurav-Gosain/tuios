//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

func (p *parityRig) write(name, body string) {
	if err := os.WriteFile(filepath.Join(p.home, name), []byte(body), 0600); err != nil {
		p.t.Fatal(err)
	}
}
func (p *parityRig) access(name string) {
	p.tt.UseScreenReader()
	p.tt.Frame()
	var b strings.Builder
	for _, node := range p.tt.AccessAll() {
		fmt.Fprintf(&b, "%v\t%q\t%v\n", node.Role, node.Name, node.Bounds)
	}
	if err := os.WriteFile(filepath.Join(p.dir, name+".tsv"), []byte(b.String()), 0644); err != nil {
		p.t.Fatal(err)
	}
}
func TestParityDay(t *testing.T) {
	p := paritySetup(t)
	t.Chdir(p.home)
	t.Setenv("ZDOTDIR", p.home)
	p.write(".zshrc", "PROMPT='studio %% ' \n")
	var saved []string
	var sid, focus string
	t.Run("start-through-quit", func(t *testing.T) {
		p.t = t
		p.mount(true)
		p.wait("first start", func() bool { return p.tt.HasText("Start a session") })
		p.access("start-names")
		p.shot("start")
		if err := p.tt.Click("New session"); err != nil {
			t.Fatal(err)
		}
		p.wait("first terminal", func() bool {
			return p.current() != nil && p.data().Focus != "" && p.panes.Pane(p.data().Focus).State.Peek() == term.Live
		})
		p.shot("first-session")
		sid = p.data().ID
		p.tt.Resize(900, 600)
		p.shot("small")
		p.access("pane-names")
		p.tt.Key(ui.Ctrl, ui.KeyB)
		p.tt.Type("|")
		p.wait("keyboard split", func() bool { return len(p.data().Panes) == 2 })
		p.wait("live split", func() bool { return p.panes.Pane(p.data().Focus).State.Peek() == term.Live })
		p.shot("keyboard-split")
		p.tt.Key(ui.Ctrl|ui.Alt, ui.KeyS)
		p.wait("keyboard stack", func() bool { return len(p.data().Stacked) == 1 })
		p.shot("keyboard-stack")
		p.tt.Key(ui.Ctrl|ui.Alt|ui.Shift, ui.KeyS)
		p.wait("keyboard unstack", func() bool { return len(p.data().Panes) == 2 })
		left := p.tree().A.Pane
		swap := ui.KeyLeft
		if p.data().Focus == left {
			swap = ui.KeyRight
		}
		if !p.tree().Row {
			swap = ui.KeyUp
			if p.data().Focus == left {
				swap = ui.KeyDown
			}
		}
		p.wait("unstacked terminal", func() bool { return p.panes.Pane(p.data().Focus).State.Peek() == term.Live })
		p.tt.Key(ui.Ctrl|ui.Alt|ui.Shift, swap)
		p.wait("keyboard swap", func() bool { return p.tree().A.Pane != left })
		p.shot("keyboard-swap")
		moved := p.data().Focus
		p.tt.Key(ui.Ctrl, ui.KeyB)
		p.tt.Type("w")
		p.tt.Type("@")
		p.wait("keyboard move", func() bool { return len(p.data().Others) == 1 && p.data().Others[0].ID == moved })
		p.shot("keyboard-move")
		p.tt.Resize(1152, 744)
		p.wait("visible focus", func() bool { return slices.Contains(p.current().Panes.Peek(), p.current().Focus.Peek()) })
		focus = p.current().Focus.Peek()
		for _, w := range p.data().Workspaces {
			saved = append(saved, w.PaneIDs...)
		}
		p.shot("before-quit")
		if !p.desk.ClickMenuItem("app.quit") || !p.quit {
			t.Fatal("client did not quit")
		}
	})
	t.Run("return", func(t *testing.T) {
		if !p.quit {
			t.Fatal("The first client did not request exit.")
		}
		p.t = t
		p.mount(false)
		p.wait("restored session", func() bool {
			return p.current() != nil && p.current().Focus.Peek() != "" && p.panes.Pane(p.current().Focus.Peek()).State.Peek() == term.Live
		})
		var current []string
		for _, w := range p.data().Workspaces {
			current = append(current, w.PaneIDs...)
		}
		if sid != p.data().ID || focus != p.current().Focus.Peek() || !slices.Equal(saved, current) || len(saved) == 0 {
			t.Error("session, panes or focus changed")
		}
		p.shot("return-light")
		p.tt.Key(ui.Ctrl|ui.Shift, ui.KeyP)
		p.tt.Type("split")
		p.shot("keyboard-palette")
		p.access("palette-names")
	})
}

func (p *parityRig) previewText(want string) {
	p.t.Helper()
	if err := p.tt.Focus("Files and folders"); err != nil {
		p.t.Fatal(err)
	}
	p.tt.Key(0, ui.KeySpace)
	p.wait("preview controls", func() bool { _, ok := p.tt.Find("Edit file"); return ok })
	if err := p.tt.Click("Edit file"); err != nil {
		p.t.Fatal(err)
	}
	if !strings.Contains(p.Files().EditText.Peek(), want) {
		p.t.Fatalf("preview %q, want %s", p.Files().EditText.Peek(), want)
	}
	if err := p.tt.Click("Cancel edit"); err != nil {
		p.t.Fatal(err)
	}
	p.tt.Frame()
	_ = p.tt.Focus("Files and folders")
}
func TestParityRemote(t *testing.T) {
	var mu sync.Mutex
	var pipe *stagePipe
	offline := false
	p := parityLink(t, func(next *stagePipe) bool {
		mu.Lock()
		defer mu.Unlock()
		if offline {
			return false
		}
		pipe = next
		return true
	})
	dest := filepath.Join(p.home, "Downloads", "tuios")
	if err := os.MkdirAll(dest, 0700); err != nil {
		t.Fatal(err)
	}
	p.write("forecast.txt", "Juniper reports 42 active jobs.\n")
	p.session("Atlas", 1)
	far := dialVC(t, p.far)
	if _, err := far.Call("new-session", map[string]any{"name": "Juniper", "cwd": p.home}); err != nil {
		t.Fatal(err)
	}
	p.mount(true)
	p.selectName("Atlas", 1)
	const host = "juniper-lab"
	up := func() bool { r, ok := p.hm.Report(host); return ok && r.Status == client.HostUp }
	p.wait("linked machine", func() bool {
		if !up() || p.ag.Remote(host) == nil {
			return false
		}
		for _, id := range p.st.Sessions.Peek() {
			if s := p.st.Session(id); s != nil && s.Name.Peek() == "Juniper" {
				return true
			}
		}
		return false
	})
	for _, id := range []string{"next_host", "prev_host"} {
		p.selectName("Atlas", 1)
		p.check(parityRow{id, "Atlas local, Juniper remote", "", "Select the remote session", func() bool { return p.current() != nil && p.current().Name.Peek() == "Juniper" }})
	}
	p.selectName("Atlas", 1)
	p.desk.ClickMenuItem("files.toggle")
	p.wait("machine pill", func() bool { return len(p.Files().Machines.Peek()) == 2 })
	if err := p.tt.Click(host); err != nil {
		t.Log(err)
		p.tt.Key(0, ui.KeyM)
	}
	p.wait("remote tree", func() bool { return p.Files().Active.Peek() == host && p.tt.HasText("forecast.txt") })
	if err := p.tt.Click("forecast.txt"); err != nil {
		t.Fatal(err)
	}
	p.previewText("42 active jobs")
	p.shot("linked-file")
	p.check(parityRow{"file_open_system", "Remote file selected", "view o", "Explain the local file restriction", func() bool { return p.tt.HasText("only files on this machine") }})
	p.check(parityRow{"file_send", "Remote preview", "click Copy to Local", "Read the local copy with 42 jobs", func() bool {
		b, err := os.ReadFile(filepath.Join(dest, "forecast.txt"))
		return err == nil && string(b) == "Juniper reports 42 active jobs.\n"
	}})
	p.wait("copy complete", func() bool { return len(p.tm.Rows.Peek()) > 0 && p.tm.Rows.Peek()[0].State == "done" })
	for _, r := range p.tm.Rows.Peek() {
		t.Log("copy", r.State, r.Error, r.Final)
	}
	p.shot("transfer")
	mu.Lock()
	offline = true
	if pipe != nil {
		_ = pipe.Close()
	}
	mu.Unlock()
	p.wait("lost host", func() bool { return !up() && len(p.Files().Machines.Peek()) == 1 })
	p.shot("offline")
	p.write("forecast.txt", "Juniper reports 39 active jobs.\n")
	mu.Lock()
	offline = false
	mu.Unlock()
	p.hm.Reconnect(host)
	p.wait("machine returns", func() bool { return up() && p.ag.Remote(host) != nil && len(p.Files().Machines.Peek()) == 2 })
	p.shot("online")
	p.Files().SelectMachine("")
	p.tt.Frame()
	p.Files().SelectMachine(host)
	p.wait("remote tree again", func() bool {
		_, ok := p.tt.Find("Files and folders")
		return ok && p.Files().Active.Peek() == host && p.tt.HasText("forecast.txt")
	})
	if err := p.tt.Click("forecast.txt"); err != nil {
		t.Fatal(err)
	}
	p.previewText("39 active jobs")
	p.shot("reconnected-file")
}

func TestParityFiles(t *testing.T) {
	p := paritySetup(t)
	p.write("draft.txt", "Draft one\n")
	p.session("Notes", 1)
	p.mount(true)
	p.selectName("Notes", 1)
	p.desk.ClickMenuItem("files.toggle")
	p.wait("local tree", func() bool { return p.tt.HasText("draft.txt") })
	pick := func() {
		if err := p.tt.Click("draft.txt"); err != nil {
			t.Log(err)
		}
		_ = p.tt.Focus("Files and folders")
	}
	pick()
	p.previewText("Draft one")
	p.check(parityRow{"file_copy_path", "draft.txt selected", "view shift+y", "Copy its absolute path to tester", func() bool { return p.tt.Clipboard() == filepath.Join(p.home, "draft.txt") }})
	exists := func(name string) bool { _, err := os.Stat(filepath.Join(p.home, name)); return err == nil }
	pick()
	p.check(parityRow{"file_delete", "draft.txt selected", "view d", "Ask before moving the file to trash", func() bool { _, ok := p.tt.Find("Move to trash"); return ok && exists("draft.txt") }})
	p.tt.Key(0, ui.KeyEscape)
	pick()
	p.check(parityRow{"file_create", "draft.txt selected", "view a > scratch.txt", "Create scratch.txt on disk", func() bool { return exists("scratch.txt") }})
	p.wait("scratch file", func() bool { return p.tt.HasText("scratch.txt") })
	if err := p.tt.Click("scratch.txt"); err != nil {
		t.Fatal(err)
	}
	_ = p.tt.Focus("Files and folders")
	p.check(parityRow{"file_rename", "scratch.txt selected", "view r > renamed.txt", "Replace scratch.txt with renamed.txt on disk", func() bool { return exists("renamed.txt") && !exists("scratch.txt") }})
	p.wait("renamed file", func() bool { return p.tt.HasText("renamed.txt") })
	if err := p.tt.Click("renamed.txt"); err != nil {
		t.Fatal(err)
	}
	_ = p.tt.Focus("Files and folders")
	p.check(parityRow{"file_delete_forever", "renamed.txt selected", "view shift+d > Delete", "Remove renamed.txt from disk", func() bool { return !exists("renamed.txt") }})
	pick()
	p.tt.Key(0, ui.KeySpace)
	p.wait("draft for editing", func() bool {
		_, ok := p.tt.Find("Edit file")
		return ok && strings.HasSuffix(p.Files().Selected.Peek(), "draft.txt")
	})
	p.check(parityRow{"file_edit", "Text file selected", "click Edit file", "Edit the selected file", p.Files().Editing.Peek})
	if p.Files().Editing.Peek() {
		p.Files().SetEditText("Draft two\n")
		p.tt.Frame()
		if err := p.tt.Click("Save file"); err != nil {
			t.Fatal(err)
		}
		p.wait("file saved", func() bool {
			b, _ := os.ReadFile(filepath.Join(p.home, "draft.txt"))
			return string(b) == "Draft two\n"
		})
		p.shot("file-saved")
	}
	pick()
	p.check(parityRow{"file_insert_path", "draft.txt selected", "view shift+i", "Type its path in the terminal", func() bool {
		pane := p.panes.Pane(p.data().Focus).Terminal()
		return pane != nil && strings.Contains(pane.Text(), "draft.txt")
	}})
}

func TestParityReview(t *testing.T) {
	p := paritySetup(t)
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = p.home
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, data)
		}
		return string(data)
	}
	git("init", "-q", "-b", "main")
	p.write(".git/info/exclude", ".cache/\n.z*\n")
	p.write("cache.go", "package atlas\n\nconst MaxSize = 4096\n")
	p.write("server.go", "package atlas\n\nconst Port = 8091\n")
	git("add", "-N", "cache.go", "server.go")
	p.session("Atlas", 1)
	p.mount(true)
	p.selectName("Atlas", 1)
	p.desk.ClickMenuItem("changes.toggle")
	rs := p.Review()
	t.Cleanup(func() {
		t.Log("review", rs.ErrText.Peek(), rs.StatusText.Peek(), rs.SelectedFile.Peek())
	})
	p.wait("two changed files", func() bool { return rs.Diff.Peek() != nil && len(rs.Diff.Peek().Files) == 2 })
	p.shot("review")
	_ = p.tt.Focus("Review screen")
	p.check(parityRow{"review_next_file", "cache.go selected", "view }", "Select server.go", func() bool { return rs.SelectedFile.Peek() == "server.go" }})
	rs.SelectedFile.Set("server.go")
	p.check(parityRow{"review_prev_file", "server.go selected", "view {", "Select cache.go", func() bool { return rs.SelectedFile.Peek() == "cache.go" }})
	rs.SelectedFile.Set("cache.go")
	for _, id := range []string{"review_next_hunk", "review_prev_hunk"} {
		rs.SelectedFile.Set("cache.go")
		rs.SelectedRow.Set("")
		key := "view ]"
		if id == "review_prev_hunk" {
			key = "view ["
		}
		p.check(parityRow{id, "One hunk, no row selected", key, "Select the only hunk", func() bool { return rs.SelectedRow.Peek() == "h:0" }})
	}
	rs.SelectedFile.Set("cache.go")
	p.tt.Frame()
	staged := func() bool {
		return strings.Contains(git("diff", "--cached", "--", "cache.go"), "+const MaxSize = 4096")
	}
	for _, r := range []struct {
		id, key string
		in      bool
	}{
		{"review_stage_hunk", "click Stage hunk", true}, {"review_unstage_hunk", "click Unstage hunk", false},
		{"review_stage_file", "click Stage file", true}, {"review_undo_stage", "view z", false},
	} {
		p.tt.Advance(200 * time.Millisecond)
		if r.id == "review_undo_stage" {
			_ = p.tt.Focus("Review screen")
		}
		p.check(parityRow{r.id, fmt.Sprintf("cache.go staged = %t", staged()), r.key, fmt.Sprintf("Git index contains MaxSize = %t", r.in), func() bool { return staged() == r.in }})
		p.tt.Advance(200 * time.Millisecond)
		if staged() == r.in {
			p.wait("index in view", func() bool { return p.tt.HasText("Unstage file") == r.in })
		}
		p.shot(r.id)
		t.Log("status", rs.StatusText.Peek(), rs.ErrText.Peek())
	}
	if !staged() {
		_ = p.tt.Click("Stage file")
		p.wait("stage before unstage", staged)
	}
	p.wait("file button", func() bool { return p.tt.HasText("Unstage file") })
	p.check(parityRow{"review_unstage_file", "cache.go in index", "click Stage file", "Remove cache.go from the index", func() bool { return !staged() }})
}
