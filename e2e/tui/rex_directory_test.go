package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

type rexDirServer struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	Sessions []struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Blocks []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
			Pane  *struct {
				Session string `json:"session"`
				Window  string `json:"window"`
			} `json:"pane"`
		} `json:"blocks"`
	} `json:"sessions"`
}

func rexDirList(t *testing.T, base string) []rexDirServer {
	t.Helper()
	out, err := tuiosCLI(t, base, "rex", "ls", "--json")
	var res struct {
		Servers []rexDirServer `json:"servers"`
	}
	if err != nil || json.Unmarshal([]byte(out[max(strings.Index(out, "{"), 0):]), &res) != nil {
		return nil
	}
	return res.Servers
}

func rexDirBlock(servers []rexDirServer, id string) (label string, pane string, ok bool) {
	for _, s := range servers {
		for _, sess := range s.Sessions {
			for _, b := range sess.Blocks {
				if b.ID == id {
					if b.Pane != nil {
						pane = b.Pane.Window
					}
					return b.Label, pane, true
				}
			}
		}
	}
	return "", "", false
}

type rexLocalServer struct {
	t    *testing.T
	rex  string
	dir  string
	sock string
	env  []string
	srv  *exec.Cmd
}

func startRexLocal(t *testing.T, base string) *rexLocalServer {
	t.Helper()
	rex, err := exec.LookPath("rex")
	if err != nil {
		t.Skip("rex is not on PATH")
	}
	dir := t.TempDir()
	run := filepath.Join(xdgDir(base, "XDG_RUNTIME_DIR"), "rex")
	if err := os.MkdirAll(run, 0o700); err != nil {
		t.Fatal(err)
	}
	r := &rexLocalServer{t: t, rex: rex, dir: dir, sock: filepath.Join(run, "server.sock")}
	r.env = append(os.Environ(), "HOME="+filepath.Join(dir, "home"), "XDG_RUNTIME_DIR="+filepath.Join(dir, "run"),
		"XDG_CONFIG_HOME="+filepath.Join(dir, "cfg"), "XDG_STATE_HOME="+filepath.Join(dir, "state"), "XDG_DATA_HOME="+filepath.Join(dir, "data"))
	for _, d := range []string{"home", "run", "cfg", "state", "data"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "init.lua"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.start()
	t.Cleanup(r.stop)
	return r
}

func (r *rexLocalServer) start() {
	r.t.Helper()
	r.srv = exec.Command(r.rex, "server", "run", "--listen", "unix://"+r.sock, "--state-dir", filepath.Join(r.dir, "state"),
		"--restore=false", "--config", filepath.Join(r.dir, "init.lua"))
	r.srv.Env = r.env
	log, _ := os.OpenFile(filepath.Join(r.dir, "server.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	r.srv.Stdout, r.srv.Stderr = log, log
	if err := r.srv.Start(); err != nil {
		r.t.Fatalf("start a scratch Rex server: %v", err)
	}
	waitTextOf(r.t, "the scratch Rex server's socket", uiTimeout*3, func() string {
		if _, err := os.Stat(r.sock); err != nil {
			return ""
		}
		return "up"
	}, func(s string) bool { return s == "up" })
}

func (r *rexLocalServer) stop() {
	if r.srv == nil {
		return
	}
	_ = r.srv.Process.Signal(os.Interrupt)
	_ = r.srv.Wait()
	r.srv = nil
	_ = os.Remove(r.sock)
}

func (r *rexLocalServer) run(args ...string) string {
	r.t.Helper()
	cmd := exec.Command(r.rex, append([]string{"--autostart=false", "-S", "unix://" + r.sock}, args...)...)
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("rex %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func (r *rexLocalServer) label(session, block, label string) {
	r.t.Helper()
	b, _ := json.Marshal(map[string]string{"session_id": session, "block_id": block, "label": label})
	r.run("api", "call", "session.set_block_label", string(b))
}

// TestRexDirectory: tuios lists the sessions and blocks of this machine's
// Rex server, opens a block in a pane, focuses that pane when the block is
// opened again, names the pane after the block's label, starts and closes
// blocks, and says when the server stops and comes back.
//
// How it could pass wrongly, written down first:
//   - The pane could run a new shell, not the block: text typed in the pane
//     must show in the Rex block's own capture.
//   - A second open could open a second pane: the window count must stay.
//   - The label could be read once at open: a label changed in Rex later
//     must reach the pane name.
//   - A close could only hide the block in tuios: Rex must no longer list it.
//   - A stopped server could keep showing "up": the status must change, with
//     the reason, and come back to up.
//
// NEGATIVE CONTROL: with [rex] list = false the daemon lists no server, and
// the first wait fails.
func TestRexDirectory(t *testing.T) {
	requireReal(t, "it runs a Rex server and a rex-attach process in a pane")
	base := t.TempDir()
	rex := startRexLocal(t, base)
	if os.Getenv("TUIOS_E2E_REX_LIST_OFF") == "1" {
		writeConfigIn(t, xdgDir(base, "XDG_CONFIG_HOME"), "[rex]\nlist = false\n")
	}
	term := startIn(t, base, startOpts{args: []string{"new", "work"}})
	waitBoot(t, term)

	var made struct {
		SessionID string `json:"session_id"`
		Windows   []struct {
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := json.Unmarshal([]byte(rex.run("new", "--json")), &made); err != nil || len(made.Windows) == 0 || len(made.Windows[0].BlockIDs) == 0 {
		t.Fatalf("rex new gave no block: %v", err)
	}
	block := made.Windows[0].BlockIDs[0]
	rex.label(made.SessionID, block, "build")

	waitTextOf(t, "the Rex block in tuios rex ls", uiTimeout*3, func() string {
		label, _, _ := rexDirBlock(rexDirList(t, base), block)
		return label
	}, func(s string) bool { return s == "build" })
	ls, _ := tuiosCLI(t, base, "rex", "ls")
	saveText(t, "rex-ls", ls)

	if out, err := tuiosCLI(t, base, "rex", "open", "build", "-s", "work"); err != nil {
		t.Fatalf("rex open: %v\n%s", err, out)
	}
	pane := waitTextOf(t, "the pane that shows the block in list-rex", uiTimeout*3, func() string {
		_, pane, _ := rexDirBlock(rexDirList(t, base), block)
		return pane
	}, func(s string) bool { return s != "" })
	if out, err := tuiosCLI(t, base, "send-text", "-s", "work", "-w", pane, "echo SURFACE-'4'2\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	waitTextOf(t, "the typed text in the Rex block itself", uiTimeout*3, func() string {
		cmd := exec.Command(rex.rex, "--autostart=false", "-S", "unix://"+rex.sock, "capture", "-b", block)
		cmd.Env = rex.env
		out, _ := cmd.CombinedOutput()
		return string(out)
	}, func(s string) bool { return strings.Contains(s, "SURFACE-42") })
	saveFrame(t, term, "rex-directory-open")

	windows := func() string {
		out, _ := tuiosCLI(t, base, "list-windows", "-s", "work")
		return out
	}
	before := strings.Count(windows(), "\n")
	if out, err := tuiosCLI(t, base, "focus-window", "-s", "work", "--relative", "next"); err != nil {
		t.Fatalf("focus next: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "rex", "open", "build", "-s", "work"); err != nil {
		t.Fatalf("rex open again: %v\n%s", err, out)
	}
	if after := strings.Count(windows(), "\n"); after != before {
		t.Errorf("ASSERTION: a second rex open of the same block changed the window list from %d to %d lines", before, after)
	}
	focused, _ := tuiosCLI(t, base, "get-window", "-s", "work", "--json")
	if !strings.Contains(focused, pane) {
		t.Errorf("ASSERTION: a second rex open did not focus the pane %s:\n%s", pane, focused)
	}

	rex.label(made.SessionID, block, "deploy")
	waitTextOf(t, "the pane named after the new Rex label", uiTimeout*3, windows,
		func(s string) bool { return strings.Contains(s, "deploy") })

	if out, err := tuiosCLI(t, base, "rex", "new", "-s", "work", "--no-focus"); err != nil {
		t.Fatalf("rex new: %v\n%s", err, out)
	}
	var fresh, freshPane string
	waitTextOf(t, "a new block with its pane in list-rex", uiTimeout*3, func() string {
		for _, s := range rexDirList(t, base) {
			for _, sess := range s.Sessions {
				for _, b := range sess.Blocks {
					if b.ID != block && b.Pane != nil {
						fresh, freshPane = b.ID, b.Pane.Window
					}
				}
			}
		}
		return fresh
	}, func(s string) bool { return s != "" })
	if out, err := tuiosCLI(t, base, "rex", "close", fresh); err != nil {
		t.Fatalf("rex close: %v\n%s", err, out)
	}
	waitTextOf(t, "the closed block gone from Rex and its pane gone from tuios", uiTimeout*3, func() string {
		_, _, inRex := rexDirBlock(rexDirList(t, base), fresh)
		return strings.Join([]string{boolWord(inRex), boolWord(strings.Contains(windows(), freshPane[:8]))}, ",")
	}, func(s string) bool { return s == "no,no" })

	rex.stop()
	waitTextOf(t, "the stopped Rex server with its reason", uiTimeout*3, func() string {
		for _, s := range rexDirList(t, base) {
			return s.Status + ": " + s.Reason
		}
		return ""
	}, func(s string) bool {
		return (strings.HasPrefix(s, "connecting") || strings.HasPrefix(s, "down")) && strings.Contains(s, "does not run")
	})
	ls, _ = tuiosCLI(t, base, "rex", "ls")
	saveText(t, "rex-ls-stopped", ls)
	rex.start()
	waitTextOf(t, "the Rex server up again", 40*time.Second, func() string {
		for _, s := range rexDirList(t, base) {
			return s.Status
		}
		return ""
	}, func(s string) bool { return s == "up" })
	alive(t, term, "after the Rex directory round trip")
}

func rexFrame(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	saveFrame(t, term, name)
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), name)
}

func boolWord(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// TestRexSidebar: the rail lists this machine's Rex server as a group with
// its blocks, a click on a block opens it in a pane, a second click focuses
// that pane, and the group says when the server stops.
//
// How it could pass wrongly, written down first:
//   - The rows could be drawn once at start: the block is made after the
//     client attaches, so only a live update shows it.
//   - The click could open a plain shell: list-rex must map the block to the
//     new pane.
//   - A second click could open a second pane: the window count must stay.
//   - A stopped server could keep its rows as if up: the header must change.
//
// NEGATIVE CONTROL: with [rex] list = false the rail shows no Rex group, and
// the first wait fails.
func TestRexSidebar(t *testing.T) {
	requireReal(t, "it runs a Rex server and a rex-attach process in a pane")
	base := t.TempDir()
	rex := startRexLocal(t, base)
	if os.Getenv("TUIOS_E2E_REX_LIST_OFF") == "1" {
		writeConfigIn(t, xdgDir(base, "XDG_CONFIG_HOME"), "[rex]\nlist = false\n")
	}
	term := startIn(t, base, startOpts{cols: 140, rows: 36, args: []string{"new", "work"}})
	waitBoot(t, term)
	if out, err := tuiosCLI(t, base, "run-command", "-s", "work", "Action", "prefix_toggle_sidebar"); err != nil {
		t.Fatalf("open the rail: %v\n%s", err, out)
	}

	var made struct {
		SessionID string `json:"session_id"`
		Windows   []struct {
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := json.Unmarshal([]byte(rex.run("new", "--json")), &made); err != nil || len(made.Windows) == 0 || len(made.Windows[0].BlockIDs) == 0 {
		t.Fatalf("rex new gave no block: %v", err)
	}
	block := made.Windows[0].BlockIDs[0]
	rex.label(made.SessionID, block, "railblock")

	if err := term.WaitForText("Rex local", uiTimeout*3); err != nil {
		t.Fatalf("ASSERTION: the rail shows no Rex group: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitForText("railblock", uiTimeout*3); err != nil {
		t.Fatalf("ASSERTION: the rail does not list the block: %v\n%s", err, term.Snapshot())
	}
	rexFrame(t, term, "rex-sidebar")

	before := windowCount(t, base, "work")
	row, col := findText(t, term, "railblock")
	mouseClick(t, term, col+1, row, tuitest.MouseLeft, 0)
	pane := waitTextOf(t, "the pane that shows the block in list-rex", uiTimeout*3, func() string {
		_, pane, _ := rexDirBlock(rexDirList(t, base), block)
		return pane
	}, func(s string) bool { return s != "" })
	if got := windowCount(t, base, "work"); got != before+1 {
		t.Fatalf("ASSERTION: the click made %d panes, want 1", got-before)
	}
	rexFrame(t, term, "rex-sidebar-open")

	if out, err := tuiosCLI(t, base, "new-window", "-s", "work"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	waitTextOf(t, "the focus on the plain pane", uiTimeout*3, func() string {
		out, _ := tuiosCLI(t, base, "get-window", "-s", "work", "--json")
		return out
	}, func(s string) bool { return s != "" && !strings.Contains(s, pane) })
	row, col = findText(t, term, "railblock")
	mouseClick(t, term, col+1, row, tuitest.MouseLeft, 0)
	waitTextOf(t, "the focus on the block's pane", uiTimeout*3, func() string {
		out, _ := tuiosCLI(t, base, "get-window", "-s", "work", "--json")
		return out
	}, func(s string) bool { return strings.Contains(s, pane) })
	if got := windowCount(t, base, "work"); got != before+2 {
		t.Fatalf("ASSERTION: the second click made a pane: %d panes, want %d", got, before+2)
	}

	rex.stop()
	err := term.WaitFor(func(s tuitest.Screen) bool {
		r := findRow(s, "Rex local")
		return r >= 0 && (strings.Contains(s.Line(r), "connecting") || strings.Contains(s.Line(r), "offline"))
	}, uiTimeout*3)
	if err != nil {
		t.Fatalf("ASSERTION: the Rex group does not show the stop: %v\n%s", err, term.Snapshot())
	}
	rexFrame(t, term, "rex-sidebar-down")
}

// TestRexAgentState: a program in a Rex block that reports it waits for the
// person (OSC 7501 blocked) puts the tuios pane that shows the block on
// needs_input and in the Inbox, and an answer typed in that pane reaches the
// program in the block.
//
// How it could pass wrongly, written down first:
//   - The state could come from the pane's own screen rules: the block's
//     program prints nothing a rule matches, and the Inbox must carry the
//     report's own message.
//   - The answer could stay in the pane: the block's own capture must show
//     what the program read.
//   - The state could stick after the answer: the pane must leave
//     needs_input when the program reports done.
//
// NEGATIVE CONTROL: with [rex] list = false the daemon does not watch the
// server, the pane never leaves its shell state, and the first wait fails.
func TestRexAgentState(t *testing.T) {
	requireReal(t, "it runs a Rex server and a rex-attach process in a pane")
	base := t.TempDir()
	rex := startRexLocal(t, base)
	if os.Getenv("TUIOS_E2E_REX_LIST_OFF") == "1" {
		writeConfigIn(t, xdgDir(base, "XDG_CONFIG_HOME"), "[rex]\nlist = false\n")
	}
	term := startIn(t, base, startOpts{cols: 140, rows: 36, args: []string{"new", "work"}})
	waitBoot(t, term)

	var made struct {
		Windows []struct {
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := json.Unmarshal([]byte(rex.run("new", "--json")), &made); err != nil || len(made.Windows) == 0 || len(made.Windows[0].BlockIDs) == 0 {
		t.Fatalf("rex new gave no block: %v", err)
	}
	block := made.Windows[0].BlockIDs[0]
	waitTextOf(t, "the Rex block in tuios rex ls", uiTimeout*3, func() string {
		_, _, ok := rexDirBlock(rexDirList(t, base), block)
		return boolWord(ok)
	}, func(s string) bool { return s == boolWord(true) })
	if out, err := tuiosCLI(t, base, "rex", "open", block, "-s", "work"); err != nil {
		t.Fatalf("rex open: %v\n%s", err, out)
	}
	pane := ""
	waitTextOf(t, "the pane that shows the block", uiTimeout*3, func() string {
		_, pane, _ = rexDirBlock(rexDirList(t, base), block)
		return pane
	}, func(s string) bool { return s != "" })

	script := filepath.Join(rex.dir, "ask.sh")
	body := "printf '\\033]7501;state=blocked:kind=question:app=demo:msg=%s\\033\\\\' \"$(printf 'Which branch?' | base64)\"\n" +
		"read ans\necho \"GOT-$ans\"\nprintf '\\033]7501;state=done:app=demo\\033\\\\'\nsleep 120\n"
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	rex.run("send", "-b", block, "sh "+script+"\n")

	waitTextOf(t, "the pane's agent state", uiTimeout*3, func() string {
		out, _ := tuiosCLI(t, base, "get-agent-state", "-s", "work", "-w", pane)
		return strings.TrimSpace(out)
	}, func(s string) bool { return s == "needs_input" })
	waitTextOf(t, "the Rex block's question in the Inbox", uiTimeout*3, func() string {
		out, _ := tuiosCLI(t, base, "list-attention")
		return out
	}, func(s string) bool { return strings.Contains(s, "Which branch?") })
	ls, _ := tuiosCLI(t, base, "list-attention")
	saveText(t, "rex-agent-inbox", ls)
	rexFrame(t, term, "rex-agent-blocked")

	if out, err := tuiosCLI(t, base, "send-text", "-s", "work", "-w", pane, "main\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	waitTextOf(t, "the answer in the Rex block itself", uiTimeout*3, func() string {
		cmd := exec.Command(rex.rex, "--autostart=false", "-S", "unix://"+rex.sock, "capture", "-b", block)
		cmd.Env = rex.env
		out, _ := cmd.CombinedOutput()
		return string(out)
	}, func(s string) bool { return strings.Contains(s, "GOT-main") })
	waitTextOf(t, "the pane's agent state after the answer", uiTimeout*3, func() string {
		out, _ := tuiosCLI(t, base, "get-agent-state", "-s", "work", "-w", pane)
		return strings.TrimSpace(out)
	}, func(s string) bool { return s == "done" })
}
