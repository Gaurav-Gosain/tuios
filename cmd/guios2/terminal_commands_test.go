//go:build linux || darwin

package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/input"
)

func (r *sameRig) print(name, text string) {
	r.t.Helper()
	for id, n := range r.names {
		session := sameTerm
		if p := r.st.Pane(id); p != nil && r.st.Under(p.Session) == r.current() {
			session = sameGuios
		}
		if n == name {
			if _, err := r.vc.Call("send-text", map[string]any{"session": session, "window": id, "text": text + "\n"}); err != nil {
				r.t.Fatal(err)
			}
		}
	}
}

// TestSameHints labels the text of the panes in both apps. The same text gets
// the same label, on one pane, on all panes and on paths only.
func TestSameHints(t *testing.T) {
	r := sameSetup(t, 3)
	r.term.Settings.ZoomSize = 100
	r.do("prev_window")
	for n, text := range map[string]string{
		"B": "see https://tuios.dev/docs and /tmp/one.txt:4 now",
		"C": "https://tuios.dev/docs /tmp/two.txt 10.0.0.1\nhttps://example.invalid/long/enough/to/run/over/the/end/of/the/row/of/a/pane",
	} {
		r.print(n, text)
	}
	r.pump(500 * time.Millisecond)
	r.settle()
	check := func(when string) {
		t.Helper()
		for _, id := range []string{config.ActionHints, "hints_all_panes", "open_path_here"} {
			if handled, _ := input.RunActionByName(id, r.term); !handled {
				t.Fatalf("the terminal has no action %s", id)
			}
			r.ch.reg.Run(actions.Entry{ID: id})
			r.pump(60 * time.Millisecond)
			want, got := r.term.HintLabels(), r.panes.HintLabels()
			if !maps.Equal(want, got) {
				t.Errorf("%s %s\n  terminal %v\n  guios    %v", when, id, want, got)
			}
			t.Logf("%s %s labels %d texts", when, id, len(got))
			r.term.CloseHints()
			r.panes.EndHints()
			r.pump(30 * time.Millisecond)
		}
	}
	check("tiled")
	r.do("toggle_zoom")
	check("zoomed")
	r.do("toggle_zoom")
	r.mode("master-stack")
	check("master-stack")
	r.mode("scrolling")
	check("scrolling")
	r.mode("floating")
	check("floating")
}

type commandRig struct {
	*parityRig
	said []string
}

func commandSetup(t *testing.T, edit func(*config.UserConfig), script string) (*commandRig, string) {
	t.Helper()
	p := paritySetup(t)
	p.config = edit
	p.session("Demo", 1)
	id := newDaemonWindow(t, p.vc, "Demo", "Work", p.home, script, 1)
	p.mount(true)
	p.selectName("Demo", 2)
	p.focus(id)
	r := &commandRig{parityRig: p}
	p.notify = func(text string) { r.said = append(r.said, text) }
	p.wait("the window shows its text", func() bool {
		x := p.panes.Pane(id)
		return x.State.Peek() == term.Live && strings.Contains(x.Terminal().Text(), "ready")
	})
	p.tt.Frame()
	return r, id
}

func (r *commandRig) run(id string) {
	r.t.Helper()
	r.said = nil
	if !r.ch.reg.Runs(actions.Entry{ID: id}) {
		r.t.Fatalf("guios does not run %s", id)
	}
	r.ch.reg.Run(actions.Entry{ID: id})
	r.tt.Frame()
}

func (r *commandRig) heard(text string) {
	r.t.Helper()
	r.wait("the message "+text, func() bool {
		return strings.Contains(strings.Join(r.said, "\n"), text) || r.tt.HasText(text)
	})
}

// TestHintsOverPanes types the labels: a label opens or copies the text of the
// pane it is on, a new focus takes the labels off.
func TestHintsOverPanes(t *testing.T) {
	r, id := commandSetup(t, nil, "printf 'https://tuios.dev/here\\nready\\n'; exec cat")
	other := newDaemonWindow(t, r.vc, "Demo", "Other", r.home, "printf 'https://tuios.dev/there\\nready\\n'; exec cat", 1)
	r.wait("the other window", func() bool {
		x := r.st.Pane(other)
		return x != nil && r.panes.Pane(other).Terminal() != nil && strings.Contains(r.panes.Pane(other).Terminal().Text(), "ready")
	})
	r.focus(id)
	r.tt.Frame()
	r.run("hints_all_panes")
	labels := r.panes.HintLabels()
	if len(labels) != 2 || !r.panes.Pane(id).Copying() || !r.panes.Pane(other).Copying() {
		t.Fatalf("labels %v", labels)
	}
	r.tt.Type(labels["https://tuios.dev/there"])
	r.tt.Frame()
	if got := r.tt.Clipboard(); got != "https://tuios.dev/there" {
		t.Errorf("the label of the other window copied %q", got)
	}
	if r.panes.Pane(id).Copying() || r.panes.Pane(other).Copying() {
		t.Error("the labels stay after a choice")
	}
	r.run("hints_all_panes")
	r.focus(other)
	r.wait("a new focus takes the labels off", func() bool { return len(r.panes.HintLabels()) == 0 })
	r.run("open_path_here")
	r.heard("No path to label in this pane.")
}

// TestOpenPathHere opens a path of a pane with the system app: once with a
// question for each type of file, never a program, and a far file as a copy.
func TestOpenPathHere(t *testing.T) {
	r, id := commandSetup(t, nil, "printf 'notes.md run.sh gone.md ready\\n' ; exec cat")
	var opened []string
	r.opens.url = func(link string) { opened = append(opened, link) }
	r.write("notes.md", "# Notes\n")
	r.write("run.sh", "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(r.home, "run.sh"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.openPathHere(id, "./notes.md:3")
	r.tt.Frame()
	if q := r.ch.asker.Shown.Peek(); q == nil || q.Title != "Open notes.md with the system app?" || q.Detail != "tuios asks once for .md files." {
		t.Fatalf("the question is %+v, opened %q, said %q", q, opened, r.said)
	}
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if len(opened) != 1 || !strings.HasSuffix(opened[0], "/notes.md") {
		t.Fatalf("opened %q", opened)
	}
	r.openPathHere(id, "./notes.md")
	if len(opened) != 2 {
		t.Errorf("a second file of the type opened %q", opened)
	}
	r.openPathHere(id, "./run.sh")
	r.heard("run.sh can run as a program.")
	r.openPathHere(id, "./gone.md")
	r.heard("gone.md is not on this machine.")

	const host = "juniper-lab"
	r.wait("the linked machine", func() bool {
		m, ok := r.hm.Report(host)
		return ok && m.Status == client.HostUp && r.ag.Remote(host) != nil
	})
	far := dialVC(t, r.far)
	if _, err := far.Call("new-session", map[string]any{"name": "Juniper", "cwd": r.home}); err != nil {
		t.Fatal(err)
	}
	window := newDaemonWindow(t, far, "Juniper", "Far", r.home, "printf 'ready\\n'; exec cat", 1)
	r.wait("the far window", func() bool { return r.st.Pane(window) != nil })
	opened = nil
	r.openPathHere(window, "./notes.md")
	r.heard("Opened a read-only copy of notes.md from " + host)
	if len(opened) != 1 || strings.Contains(opened[0], r.home+"/notes.md") {
		t.Errorf("the far file opened %q", opened)
	}
}

// TestPaletteKeepsTheKeys moves the focus to another pane while the palette is
// open. The palette keeps the keys, and the pane takes them when it closes.
func TestPaletteKeepsTheKeys(t *testing.T) {
	r, id := commandSetup(t, nil, "echo ready; exec cat")
	other := newDaemonWindow(t, r.vc, "Demo", "Other", r.home, "echo ready; exec cat", 1)
	text := func(id string) string {
		if x := r.panes.Pane(id).Terminal(); x != nil {
			return x.Text()
		}
		return ""
	}
	r.wait("the other window", func() bool { return r.st.Pane(other) != nil && strings.Contains(text(other), "ready") })
	r.focus(id)
	r.tt.Advance(100 * time.Millisecond)
	r.ch.palette.Show()
	r.tt.Frame()
	title := actions.TitleOf("toggle_time_marks")
	r.tt.Type(title[:4])
	if _, err := r.vc.Call("focus-window", map[string]any{"session": "Demo", "window": other}); err != nil {
		t.Fatal(err)
	}
	r.wait("the new focus", func() bool { return r.st.Active().Focus.Peek() == other })
	r.tt.Advance(200 * time.Millisecond)
	r.tt.Type(title[4:])
	if q := r.ch.palette.Query.Peek(); q != title {
		t.Fatalf("the palette has %q", q)
	}
	r.tt.Key(0, ui.KeyEnter)
	if r.ch.palette.Open.Peek() || !r.panes.TimeMarks() {
		t.Fatal("Enter does not run the command")
	}
	r.tt.Advance(300 * time.Millisecond)
	r.tt.Type("hello")
	r.wait("the keys in the new pane", func() bool { return strings.Contains(text(other), "hello") })
	if strings.Contains(text(id), "hello") || strings.Contains(text(other), title[4:]) {
		t.Fatalf("the keys went to the wrong place: %q and %q", text(id), text(other))
	}
}

// TestTimeMarks shows when a command ran, at its row, also after a scroll, and
// hides the times again.
func TestTimeMarks(t *testing.T) {
	mark := func(kind string) string { return "\\033]133;" + kind + "\\007" }
	script := "printf '" + mark("A") + "$ first\\n" + mark("C") + "'; sleep 0.2; printf 'done\\n" + mark("D;3") + mark("A") + "ready\\n'; read x; seq 200; exec cat"
	r, id := commandSetup(t, nil, script)
	r.run("toggle_time_marks")
	r.heard("Time marks are on.")
	r.wait("the time of the command", func() bool { return r.tt.HasText(" · exit 3") })
	if _, err := r.vc.Call("send-text", map[string]any{"session": "Demo", "window": id, "text": "\n"}); err != nil {
		t.Fatal(err)
	}
	r.wait("the time leaves with its row", func() bool { return !r.tt.HasText(" · exit 3") })
	r.panes.Pane(id).Terminal().ScrollToRow(0)
	r.wait("the time comes back with its row", func() bool { return r.tt.HasText(" · exit 3") })
	r.run("toggle_time_marks")
	r.heard("Time marks are off.")
	r.wait("the times go", func() bool { return !r.tt.HasText(" · exit 3") })
}

// TestEditScrollback opens the scrollback in the editor in a new window, and
// the file goes when the editor ends.
func TestEditScrollback(t *testing.T) {
	dir := t.TempDir()
	editor := filepath.Join(dir, "vim")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + dir + "/args\nfor f; do :; done\ncase $f in +*) f=$2;; esac\ncp \"$f\" " + dir + "/copy\nwhile [ ! -e " + dir + "/stop ]; do sleep 0.05; done\n"
	if err := os.WriteFile(editor, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	r, _ := commandSetup(t, func(c *config.UserConfig) { c.Appearance.Sidebar.Editor = editor }, "seq 300; echo ready; exec cat")
	before := len(r.data().Panes)
	r.run("edit_scrollback")
	r.wait("the editor has the text", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "copy"))
		return strings.Contains(string(b), "ready")
	})
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	text, _ := os.ReadFile(filepath.Join(dir, "copy"))
	if !strings.HasPrefix(string(text), "1\n2\n3\n") {
		t.Errorf("the file starts with %q", text[:min(len(text), 20)])
	}
	var file string
	for _, a := range strings.Fields(string(args)) {
		if strings.HasSuffix(a, scrollbackFile) {
			file = a
		}
	}
	if info, err := os.Stat(filepath.Dir(file)); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("the folder of %q: %v %v", file, info, err)
	}
	r.wait("a new window", func() bool { return len(r.data().Panes) == before+1 })
	if err := os.WriteFile(filepath.Join(dir, "stop"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.wait("the file goes", func() bool { _, err := os.Stat(filepath.Dir(file)); return os.IsNotExist(err) })
	t.Logf("the editor ran with %q", args)
}

// TestControlProfiles turns the simple controls on and off. It asks first when
// the config file sets keys that the profile also sets.
func TestControlProfiles(t *testing.T) {
	r, _ := commandSetup(t, nil, "echo ready; exec cat")
	at, err := config.GetConfigPath()
	if err != nil || !strings.HasPrefix(at, os.TempDir()+"/") {
		t.Fatalf("the config is %q: %v", at, err)
	}
	read := func() string { b, _ := os.ReadFile(at); return string(b) }
	if err := os.WriteFile(at, []byte("[keybindings]\nwindow_mode = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run("use_simple_controls")
	r.wait("the question", func() bool { return r.tt.HasText("Use the Simple values?") })
	if err := r.tt.Click("Use the Simple values"); err != nil {
		t.Fatal(err)
	}
	r.heard("Simple controls are on. tuios removed 1 setting")
	if c := read(); !strings.Contains(c, "simple") || strings.Contains(c, "window_mode") {
		t.Errorf("the config file is\n%s", c)
	}
	r.run("use_keyboard_controls")
	r.heard("Keyboard controls are on.")
	if strings.Contains(read(), "\"simple\"") {
		t.Errorf("the config file is\n%s", read())
	}
	r.run("use_simple_controls")
	r.heard("Simple controls are on.")
}

// TestLocations runs a command, filters what it prints and opens one place in
// the editor.
func TestLocations(t *testing.T) {
	r, id := commandSetup(t, func(c *config.UserConfig) { c.Appearance.Sidebar.Editor = "tail -f" }, "echo ready; exec cat")
	r.write("a.txt", "one\ntwo\nthree\n")
	r.write("b.txt", "four\nfive\n")
	r.run("open_locate")
	r.tt.Type("grep -n . a.txt b.txt")
	r.tt.Key(0, ui.KeyEnter)
	r.wait("the locations", func() bool { return r.tt.HasText("5 locations") && r.tt.HasText("a.txt:1") })
	r.tt.Type("five")
	r.wait("one location", func() bool { return r.tt.HasText("b.txt:2") && !r.tt.HasText("a.txt:1") })
	before := len(r.data().Panes)
	r.tt.Key(0, ui.KeyEnter)
	r.wait("the editor", func() bool { return len(r.data().Panes) == before+1 })
	if r.ch.locate.Open.Peek() {
		t.Error("the list stays open")
	}
	r.focus(id)
}

// TestNewTaskForm files a card from the form.
func TestNewTaskForm(t *testing.T) {
	r, _ := commandSetup(t, nil, "echo ready; exec cat")
	r.run("prefix_new_task")
	r.wait("the form", func() bool { return r.ch.newTask.Open.Peek() && !r.ch.newTask.Reading.Peek() })
	if !r.ch.newTask.File(false) && r.ch.newTask.Notice.Peek() == "" {
		t.Error("an empty card gives no notice")
	}
	r.tt.Type("Fix the tests")
	r.tt.Frame()
	r.ch.newTask.File(false)
	r.heard("Added ")
	raw, err := r.vc.Call("list-tasks", map[string]any{"session": "Demo"})
	if err != nil || !strings.Contains(string(raw), "Fix the tests") {
		t.Fatalf("the cards are %s: %v", raw, err)
	}
}

// TestReading shows the release notes and an answer of the help.
func TestReading(t *testing.T) {
	r, _ := commandSetup(t, nil, "echo ready; exec cat")
	r.run("release_notes")
	r.wait("the release notes", func() bool { return r.ch.reader.Open() })
	r.ch.reader.Close()
	r.tt.Frame()
	r.run("search_help")
	r.wait("the help search", func() bool { return r.ch.palette.Open.Peek() })
	r.tt.Type("scrollback")
	r.tt.Frame()
	r.tt.Key(0, ui.KeyEnter)
	r.wait("an answer", func() bool { return r.ch.reader.Open() })
}

func TestCommandFrames(t *testing.T) {
	dir := os.Getenv("GUIOS_SAME_FRAMES")
	if dir == "" {
		t.Skip("Set GUIOS_SAME_FRAMES to write the frames.")
	}
	for _, dark := range []bool{true, false} {
		suffix := map[bool]string{true: "-dark", false: "-light"}[dark]
		t.Run(suffix[1:], func(t *testing.T) { commandFrames(t, dir, suffix, dark) })
	}
}

func commandFrames(t *testing.T, dir, suffix string, dark bool) {
	p := paritySetup(t)
	p.dir = dir
	p.session("Atlas", 1)
	r := &commandRig{parityRig: p}
	r.write("server.go", "package main\n\nimport \"net/http\"\n\nfunc main() {\n\t// TODO: read the port from the config\n\tport := \":8080\"\n\thttp.HandleFunc(\"/\", index)\n\thttp.ListenAndServe(port, nil)\n}\n")
	r.write("index.go", "package main\n\nimport \"net/http\"\n\n// TODO: show the version\nfunc index(w http.ResponseWriter, _ *http.Request) {\n\tw.Write([]byte(\"ok\"))\n}\n")
	mark := func(kind string) string { return "\\033]133;" + kind + "\\007" }
	ran := func(cmd, wait, out, exit string) string {
		return "printf '" + mark("A") + "$ " + cmd + "\\n" + mark("C") + "'; sleep " + wait + "; printf '" + out + "\\n" + mark("D;"+exit) + "'; "
	}
	web := newDaemonWindow(t, p.vc, "Atlas", "web", p.home, ran("go build ./...", "0.3", "./server.go:6:2: port is not used\\nsee https://go.dev/ref/spec", "1")+ran("git log -1", "0.1", "9f2c41d0 fix: read the port\\n ./index.go | 4 ++--", "0")+"printf '"+mark("A")+"ready$ '; exec cat", 1)
	api := newDaemonWindow(t, p.vc, "Atlas", "api", p.home, ran("curl -i 127.0.0.1:8080", "0.2", "HTTP/1.1 200 OK\\nhttps://tuios.dev/docs\\n/var/log/web/access.log", "0")+"printf '"+mark("A")+"ready$ '; exec cat", 1)
	p.mount(dark)
	p.selectName("Atlas", 3)
	p.wait("the text", func() bool {
		for _, id := range []string{web, api} {
			if x := p.panes.Pane(id).Terminal(); x == nil || !strings.Contains(x.Text(), "ready$") {
				return false
			}
		}
		return true
	})
	p.focus(web)
	settle := func() {
		for range 8 {
			time.Sleep(50 * time.Millisecond)
			p.tt.Frame()
			p.tt.Advance(120 * time.Millisecond)
		}
	}
	shot := func(name string) {
		settle()
		p.shot(name + suffix)
	}
	settle()
	r.run("toggle_time_marks")
	p.tt.Advance(6 * time.Second)
	shot("time-marks")
	r.run("toggle_time_marks")
	p.tt.Advance(6 * time.Second)
	settle()
	r.run("hints")
	shot("hints-one")
	p.panes.EndHints()
	r.run("hints_all_panes")
	shot("hints-all")
	p.panes.EndHints()
	p.openPathHere(web, "./server.go")
	shot("open-here")
	p.ch.asker.Shown.Set(nil)
	settle()
	r.run("open_locate")
	shot("locations-ask")
	p.tt.Type("grep -n TODO server.go index.go")
	p.tt.Key(0, ui.KeyEnter)
	shot("locations")
	p.ch.locate.Close()
	r.run("prefix_new_task")
	shot("new-task")
	p.ch.newTask.Open.Set(false)
	r.run("release_notes")
	shot("release-notes")
	p.ch.reader.Close()
	settle()
	r.run("search_help")
	p.tt.Type("scrollback")
	shot("search-help")
	p.tt.Key(0, ui.KeyEnter)
	shot("help-answer")
	p.ch.reader.Close()
	p.ch.palette.Open.Set(false)
	at, err := config.GetConfigPath()
	if err != nil || !strings.HasPrefix(at, os.TempDir()+"/") {
		t.Fatalf("the config is %q: %v", at, err)
	}
	if err := os.WriteFile(at, []byte("[keybindings]\nwindow_mode = true\n[dock]\nleft = [\"session\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run("use_simple_controls")
	shot("simple-controls")
}
